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

/// Sign in with Apple through the system sheet: answers the identity token and authorization code.
@MainActor
final class AppleAuth: NSObject, ASAuthorizationControllerDelegate, ASAuthorizationControllerPresentationContextProviding {
    private var cont: CheckedContinuation<(token: String, code: String), Error>?
    private var controller: ASAuthorizationController?

    /// nonce is the SHA-256 (hex) the identity token should carry (mobilecore AccountAppleNonce).
    func start(nonce: String) async throws -> (token: String, code: String) {
        try await withCheckedThrowingContinuation { cont in
            self.cont = cont
            let req = ASAuthorizationAppleIDProvider().createRequest()
            req.requestedScopes = [.fullName, .email]
            req.nonce = nonce
            let c = ASAuthorizationController(authorizationRequests: [req])
            c.delegate = self
            c.presentationContextProvider = self
            controller = c
            c.performRequests()
        }
    }

    private func finish(_ r: Result<(token: String, code: String), Error>) {
        controller = nil
        cont?.resume(with: r)
        cont = nil
    }

    nonisolated func authorizationController(controller: ASAuthorizationController, didCompleteWithAuthorization authorization: ASAuthorization) {
        let cred = authorization.credential as? ASAuthorizationAppleIDCredential
        let token = cred?.identityToken.flatMap { String(data: $0, encoding: .utf8) } ?? ""
        let code = cred?.authorizationCode.flatMap { String(data: $0, encoding: .utf8) } ?? ""
        Task { @MainActor in
            if token.isEmpty {
                self.finish(.failure(NSError(domain: "AnyRemote", code: 0, userInfo: [NSLocalizedDescriptionKey: "Apple 没有给出登录凭证，请重试"])))
            } else {
                self.finish(.success((token, code)))
            }
        }
    }

    nonisolated func authorizationController(controller: ASAuthorizationController, didCompleteWithError error: Error) {
        let canceled = (error as? ASAuthorizationError)?.code == .canceled
        Task { @MainActor in self.finish(.failure(canceled ? WebAuth.Canceled() : error)) }
    }

    nonisolated func presentationAnchor(for controller: ASAuthorizationController) -> ASPresentationAnchor {
        MainActor.assumeIsolated {
            let scenes = UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }
            let scene = scenes.first { $0.activationState == .foregroundActive } ?? scenes.first
            if let w = scene?.windows.first(where: \.isKeyWindow) ?? scene?.windows.first { return w }
            return ASPresentationAnchor()
        }
    }
}
