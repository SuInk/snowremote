import AVFoundation
import UIKit

// QRScanPlugin scans a QR code with the camera in a native full-screen sheet and
// answers with its text. Go calls "scan"; a "Cancelled" failure means the user
// closed the sheet, "Denied" that the camera is off for the app.

private final class ScannerViewController: UIViewController, AVCaptureMetadataOutputObjectsDelegate {
    private let session = AVCaptureSession()
    private var preview: AVCaptureVideoPreviewLayer?
    private var reply: PluginReply?

    init(reply: @escaping PluginReply) {
        self.reply = reply
        super.init(nibName: nil, bundle: nil)
        modalPresentationStyle = .fullScreen
    }

    required init?(coder: NSCoder) { fatalError("unused") }

    override var preferredStatusBarStyle: UIStatusBarStyle { .lightContent }

    override func viewDidLoad() {
        super.viewDidLoad()
        view.backgroundColor = .black

        guard let device = AVCaptureDevice.default(for: .video),
              let input = try? AVCaptureDeviceInput(device: device) else {
            finish(.failure(PluginFailure("NoCamera", "no camera")))
            return
        }
        let output = AVCaptureMetadataOutput()
        session.beginConfiguration()
        if session.canAddInput(input) { session.addInput(input) }
        if session.canAddOutput(output) { session.addOutput(output) }
        session.commitConfiguration()
        if output.availableMetadataObjectTypes.contains(.qr) {
            output.setMetadataObjectsDelegate(self, queue: .main)
            output.metadataObjectTypes = [.qr]
        }

        let layer = AVCaptureVideoPreviewLayer(session: session)
        layer.videoGravity = .resizeAspectFill
        view.layer.addSublayer(layer)
        preview = layer

        // The frame to aim at.
        let frame = UIView()
        frame.translatesAutoresizingMaskIntoConstraints = false
        frame.layer.borderColor = UIColor.white.cgColor
        frame.layer.borderWidth = 3
        frame.layer.cornerRadius = 24
        frame.layer.cornerCurve = .continuous
        view.addSubview(frame)

        let hint = UILabel()
        hint.translatesAutoresizingMaskIntoConstraints = false
        hint.text = "对准电脑上「本机被控」页的二维码"
        hint.textColor = .white
        hint.font = .preferredFont(forTextStyle: .body)
        hint.textAlignment = .center
        hint.numberOfLines = 0
        view.addSubview(hint)

        var config: UIButton.Configuration
        if #available(iOS 26.0, *) {
            config = .glass()
        } else {
            config = .gray()
            config.baseForegroundColor = .white
            config.baseBackgroundColor = UIColor(white: 0.2, alpha: 0.7)
        }
        config.image = UIImage(systemName: "xmark")
        config.cornerStyle = .capsule
        let close = UIButton(configuration: config, primaryAction: UIAction { [weak self] _ in
            self?.finish(.failure(PluginFailure("Cancelled")))
        })
        close.translatesAutoresizingMaskIntoConstraints = false
        close.accessibilityLabel = "关闭"
        view.addSubview(close)

        NSLayoutConstraint.activate([
            frame.centerXAnchor.constraint(equalTo: view.centerXAnchor),
            frame.centerYAnchor.constraint(equalTo: view.centerYAnchor, constant: -40),
            frame.widthAnchor.constraint(equalTo: view.widthAnchor, multiplier: 0.66),
            frame.heightAnchor.constraint(equalTo: frame.widthAnchor),
            hint.topAnchor.constraint(equalTo: frame.bottomAnchor, constant: 28),
            hint.leadingAnchor.constraint(equalTo: view.layoutMarginsGuide.leadingAnchor),
            hint.trailingAnchor.constraint(equalTo: view.layoutMarginsGuide.trailingAnchor),
            close.topAnchor.constraint(equalTo: view.safeAreaLayoutGuide.topAnchor, constant: 12),
            close.trailingAnchor.constraint(equalTo: view.layoutMarginsGuide.trailingAnchor),
            close.widthAnchor.constraint(equalToConstant: 44),
            close.heightAnchor.constraint(equalToConstant: 44),
        ])
    }

    override func viewDidLayoutSubviews() {
        super.viewDidLayoutSubviews()
        preview?.frame = view.bounds
    }

    override func viewWillAppear(_ animated: Bool) {
        super.viewWillAppear(animated)
        let s = session
        DispatchQueue.global(qos: .userInitiated).async { s.startRunning() }
    }

    override func viewWillDisappear(_ animated: Bool) {
        super.viewWillDisappear(animated)
        let s = session
        DispatchQueue.global(qos: .userInitiated).async { s.stopRunning() }
    }

    func metadataOutput(_ output: AVCaptureMetadataOutput, didOutput objects: [AVMetadataObject], from connection: AVCaptureConnection) {
        guard let code = objects.first as? AVMetadataMachineReadableCodeObject,
              let text = code.stringValue, !text.isEmpty else { return }
        UINotificationFeedbackGenerator().notificationOccurred(.success)
        finish(.success(["text": text]))
    }

    private func finish(_ result: Result<Any?, PluginFailure>) {
        guard let r = reply else { return }
        reply = nil
        let s = session
        DispatchQueue.global(qos: .userInitiated).async { s.stopRunning() }
        if presentingViewController != nil {
            dismiss(animated: true) { r(result) }
        } else {
            r(result)
        }
    }
}

final class QRScanPlugin: MyGoPlugin {
    func call(_ method: String, _ args: [String: Any], _ reply: @escaping PluginReply) {
        guard method == "scan" else {
            return reply(.failure(PluginFailure("NoMethod", method)))
        }
        switch AVCaptureDevice.authorizationStatus(for: .video) {
        case .authorized:
            present(reply)
        case .notDetermined:
            AVCaptureDevice.requestAccess(for: .video) { granted in
                DispatchQueue.main.async {
                    if granted { self.present(reply) } else { reply(.failure(PluginFailure("Denied"))) }
                }
            }
        default:
            reply(.failure(PluginFailure("Denied")))
        }
    }

    private func present(_ reply: @escaping PluginReply) {
        guard let top = Self.topViewController() else {
            return reply(.failure(PluginFailure("NoWindow")))
        }
        top.present(ScannerViewController(reply: reply), animated: true)
    }

    private static func topViewController() -> UIViewController? {
        let scenes = UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }
        let window = scenes.flatMap { $0.windows }.first { $0.isKeyWindow } ?? scenes.first?.windows.first
        var vc = window?.rootViewController
        while let p = vc?.presentedViewController { vc = p }
        return vc
    }
}
