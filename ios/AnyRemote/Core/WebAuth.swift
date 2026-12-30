import AuthenticationServices
import UIKit

/// Opens a sign-in page in the system's web-auth sheet and answers the URL it ends on.
@MainActor
final class WebAuth: NSObject, ASWebAuthenticationPresentationContextProviding {
    /// Thrown when the person closes the sheet: no error to show.
    struct Canceled: Error {}

    private var session: ASWebAuthenticationSession?

    func start(_ url: URL, callbackScheme: String, afresh: Bool = false) async throws -> URL {
        try await withCheckedThrowingContinuation { (cont: CheckedContinuation<URL, Error>) in
            let s = ASWebAuthenticationSession(url: url, callbackURLScheme: callbackScheme) { [weak self] callback, error in
                Task { @MainActor in self?.session = nil }
                if let callback {
                    cont.resume(returning: callback)
                } else if let e = error as? ASWebAuthenticationSessionError, e.code == .canceledLogin {
                    cont.resume(throwing: Canceled())
                } else {
                    cont.resume(throwing: error ?? Canceled())
                }
            }
            s.presentationContextProvider = self
            s.prefersEphemeralWebBrowserSession = afresh // else signed in there at once as last time
            session = s
            if !s.start() {
                session = nil
                cont.resume(throwing: NSError(domain: "SnowRemote", code: 0, userInfo: [NSLocalizedDescriptionKey: "无法打开登录页面"]))
            }
        }
    }

    /// Closes the sheet, if open (its start throws Canceled).
    func cancel() {
        session?.cancel()
        session = nil
    }

    nonisolated func presentationAnchor(for session: ASWebAuthenticationSession) -> ASPresentationAnchor {
        MainActor.assumeIsolated {
            let scenes = UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }
            let scene = scenes.first { $0.activationState == .foregroundActive } ?? scenes.first
            if let w = scene?.windows.first(where: \.isKeyWindow) ?? scene?.windows.first { return w }
            return ASPresentationAnchor()
        }
    }
}
