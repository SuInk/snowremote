import AuthenticationServices
import UIKit

/// Opens a sign-in page in the system's web-auth sheet and answers the URL it ends on.
@MainActor
final class WebAuth: NSObject, ASWebAuthenticationPresentationContextProviding {
    /// Thrown when the person closes the sheet: no error to show.
    struct Canceled: Error {}

    private var session: ASWebAuthenticationSession?

    private var pending: (id: UUID, continuation: CheckedContinuation<URL, Error>)?

    private var googleReturn: (scheme: String, state: String)?

    // Some browsers deliver the callback to the app scene instead of the web session.
    func receiveGoogleReturn(_ url: URL) -> Bool {
        guard let pending, let expected = googleReturn,
              url.scheme == expected.scheme, url.host == nil, url.path == "/oauth2redirect",
              let query = URLComponents(url: url, resolvingAgainstBaseURL: false)?.queryItems,
              query.first(where: { $0.name == "state" })?.value == expected.state,
              query.contains(where: { ($0.name == "code" || $0.name == "error") && $0.value?.isEmpty == false })
        else { return false }
        let current = session
        finish(pending.id, .success(url))
        current?.cancel()
        return true
    }

    func start(_ url: URL, callbackScheme: String, afresh: Bool = false) async throws -> URL {
        try await runSession(page: url, scheme: callbackScheme) { complete in
            let s = ASWebAuthenticationSession(url: url, callbackURLScheme: callbackScheme) { callback, error in
                Task { @MainActor in complete(callback, error) }
            }
            s.presentationContextProvider = self
            s.prefersEphemeralWebBrowserSession = afresh // else signed in there at once as last time
            session = s
            return s.start()
        }
    }

    // A failed start can also deliver a callback. Cancellation callbacks can arrive
    // after a replacement sheet opens. Only the current attempt may finish once.
    func runSession(page: URL? = nil, scheme: String = "", _ launch: (@escaping @MainActor (URL?, Error?) -> Void) -> Bool) async throws -> URL {
        cancel()
        if let page, scheme.hasPrefix("com.googleusercontent.apps."),
           let state = URLComponents(url: page, resolvingAgainstBaseURL: false)?.queryItems?.first(where: { $0.name == "state" })?.value,
           !state.isEmpty {
            googleReturn = (scheme, state)
        }
        let id = UUID()
        return try await withCheckedThrowingContinuation { continuation in
            pending = (id, continuation)
            let started = launch { [weak self] callback, error in
                if let callback {
                    self?.finish(id, .success(callback))
                } else if let e = error as? ASWebAuthenticationSessionError, e.code == .canceledLogin {
                    self?.finish(id, .failure(Canceled()))
                } else {
                    self?.finish(id, .failure(error ?? Canceled()))
                }
            }
            if !started {
                finish(id, .failure(NSError(domain: "SnowRemote", code: 0, userInfo: [NSLocalizedDescriptionKey: "无法打开登录页面"])))
            }
        }
    }

    private func finish(_ id: UUID, _ result: Result<URL, Error>) {
        guard let pending, pending.id == id else { return }
        self.pending = nil
        googleReturn = nil
        session = nil
        pending.continuation.resume(with: result)
    }

    /// Closes the sheet, if open (its start throws Canceled).
    func cancel() {
        guard let pending else { return }
        let current = session
        finish(pending.id, .failure(Canceled()))
        current?.cancel()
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
                self.finish(.failure(NSError(domain: "AnyRemote", code: 0, userInfo: [NSLocalizedDescriptionKey: "未获取到 Apple 登录凭证，请重试"])))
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
