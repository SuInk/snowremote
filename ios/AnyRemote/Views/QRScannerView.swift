import AVFoundation
import SwiftUI
import UIKit

/// The camera, full screen, reading the first QR code it sees.
struct QRScannerView: View {
    var onCode: (String) -> Void
    @Environment(\.dismiss) private var dismiss
    @State private var denied = AVCaptureDevice.authorizationStatus(for: .video) == .denied

    var body: some View {
        ZStack {
            if denied {
                ContentUnavailableView {
                    Label("没有相机权限", systemImage: "camera.fill")
                } description: {
                    Text("到「设置 › AnyRemote」里打开相机，才能扫码连接电脑。")
                } actions: {
                    Button("打开设置") {
                        if let url = URL(string: UIApplication.openSettingsURLString) { UIApplication.shared.open(url) }
                    }
                    .buttonStyle(.borderedProminent)
                }
            } else {
                CameraPreview(onCode: { code in
                    UINotificationFeedbackGenerator().notificationOccurred(.success)
                    onCode(code)
                    dismiss()
                }, onDenied: { denied = true })
                .ignoresSafeArea()

                RoundedRectangle(cornerRadius: 28, style: .continuous)
                    .stroke(.white, lineWidth: 3)
                    .frame(width: 250, height: 250)
                    .offset(y: -40)

                VStack {
                    Spacer()
                    Text("对准电脑上「本机被控」页的二维码")
                        .font(.body)
                        .foregroundStyle(.white)
                        .padding(.horizontal, 18)
                        .padding(.vertical, 10)
                        .background(.ultraThinMaterial, in: Capsule())
                        .padding(.bottom, 60)
                }
            }
        }
        .background(Color.black)
        .overlay(alignment: .topTrailing) {
            Button {
                dismiss()
            } label: {
                Image(systemName: "xmark")
                    .font(.system(size: 17, weight: .semibold))
                    .frame(width: 44, height: 44)
            }
            .glassButtonStyle()
            .buttonBorderShape(.circle)
            .tint(denied ? nil : .white)
            .padding(.trailing, 16)
            .padding(.top, 8)
            .accessibilityLabel("关闭")
        }
    }
}

private struct CameraPreview: UIViewRepresentable {
    var onCode: (String) -> Void
    var onDenied: () -> Void

    func makeUIView(context: Context) -> PreviewView {
        let v = PreviewView()
        v.onCode = onCode
        v.onDenied = onDenied
        v.start()
        return v
    }

    func updateUIView(_ v: PreviewView, context: Context) {}

    static func dismantleUIView(_ v: PreviewView, coordinator: ()) {
        v.stop()
    }

    final class PreviewView: UIView, AVCaptureMetadataOutputObjectsDelegate {
        override class var layerClass: AnyClass { AVCaptureVideoPreviewLayer.self }
        private let session = AVCaptureSession()
        private var done = false
        var onCode: ((String) -> Void)?
        var onDenied: (() -> Void)?

        func start() {
            let layer = self.layer as! AVCaptureVideoPreviewLayer
            layer.session = session
            layer.videoGravity = .resizeAspectFill
            AVCaptureDevice.requestAccess(for: .video) { granted in
                DispatchQueue.main.async {
                    guard granted else { self.onDenied?(); return }
                    self.configure()
                }
            }
        }

        private func configure() {
            guard let device = AVCaptureDevice.default(for: .video),
                  let input = try? AVCaptureDeviceInput(device: device) else { return }
            let output = AVCaptureMetadataOutput()
            session.beginConfiguration()
            if session.canAddInput(input) { session.addInput(input) }
            if session.canAddOutput(output) { session.addOutput(output) }
            session.commitConfiguration()
            if output.availableMetadataObjectTypes.contains(.qr) {
                output.setMetadataObjectsDelegate(self, queue: .main)
                output.metadataObjectTypes = [.qr]
            }
            let s = session
            DispatchQueue.global(qos: .userInitiated).async { s.startRunning() }
        }

        func stop() {
            let s = session
            DispatchQueue.global(qos: .userInitiated).async { s.stopRunning() }
        }

        func metadataOutput(_ output: AVCaptureMetadataOutput, didOutput objects: [AVMetadataObject], from connection: AVCaptureConnection) {
            guard !done, let code = objects.first as? AVMetadataMachineReadableCodeObject,
                  let text = code.stringValue, !text.isEmpty else { return }
            done = true
            stop()
            onCode?(text)
        }
    }
}
