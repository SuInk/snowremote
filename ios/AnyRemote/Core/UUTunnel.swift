import Darwin
import Foundation
import UURemoteKit

/// A way to an AnyRemote computer through UU Remote: a TCP port on this phone (127.0.0.1) whose
/// connections UU's port mapping carries to AnyRemote on the computer. AnyRemote's connection is
/// end-to-end encrypted, so UU only carries bytes it can't read.
///
/// A connection that closes before sending anything (the core's race checks a port answers by
/// connecting and closing) never opens a UU stream, so only a real connection reaches UU.
final class UUTunnel: @unchecked Sendable {
    let deviceID: String
    let remotePort: UInt16
    private(set) var localPort: UInt16 = 0
    private var listenFD: Int32 = -1
    private let open: @Sendable () async throws -> Int32
    private let queue = DispatchQueue(label: "dev.suink.anyremote.uu-tunnel")
    private var source: DispatchSourceRead?

    /// `open` makes a stream to AnyRemote on the computer and returns its descriptor.
    init(deviceID: String, remotePort: UInt16, open: @escaping @Sendable () async throws -> Int32) {
        self.deviceID = deviceID
        self.remotePort = remotePort
        self.open = open
    }

    var endpoint: String { "127.0.0.1:\(localPort)" }

    /// Starts listening on a free loopback port.
    func start() throws {
        let fd = socket(AF_INET, SOCK_STREAM, 0)
        guard fd >= 0 else { throw UUPortMappingFailure("socket: \(errno)") }
        var on: Int32 = 1
        setsockopt(fd, SOL_SOCKET, SO_REUSEADDR, &on, socklen_t(MemoryLayout<Int32>.size))
        var addr = sockaddr_in()
        addr.sin_len = UInt8(MemoryLayout<sockaddr_in>.size)
        addr.sin_family = sa_family_t(AF_INET)
        addr.sin_addr.s_addr = inet_addr("127.0.0.1")
        addr.sin_port = 0
        let bound = withUnsafePointer(to: &addr) {
            $0.withMemoryRebound(to: sockaddr.self, capacity: 1) { bind(fd, $0, socklen_t(MemoryLayout<sockaddr_in>.size)) }
        }
        guard bound == 0, listen(fd, 16) == 0 else {
            close(fd)
            throw UUPortMappingFailure("bind/listen: \(errno)")
        }
        var got = sockaddr_in()
        var len = socklen_t(MemoryLayout<sockaddr_in>.size)
        _ = withUnsafeMutablePointer(to: &got) {
            $0.withMemoryRebound(to: sockaddr.self, capacity: 1) { getsockname(fd, $0, &len) }
        }
        localPort = UInt16(bigEndian: got.sin_port)
        listenFD = fd
        let src = DispatchSource.makeReadSource(fileDescriptor: fd, queue: queue)
        src.setEventHandler { [weak self] in self?.acceptOne() }
        src.setCancelHandler { close(fd) }
        src.resume()
        source = src
    }

    func stop() {
        source?.cancel()
        source = nil
        listenFD = -1
    }

    deinit { source?.cancel() }

    private func acceptOne() {
        let client = accept(listenFD, nil, nil)
        guard client >= 0 else { return }
        var on: Int32 = 1
        setsockopt(client, SOL_SOCKET, SO_NOSIGPIPE, &on, socklen_t(MemoryLayout<Int32>.size))
        Thread.detachNewThread { [open] in
            // Wait for the first bytes: a bare connect-and-close is only the core checking the port.
            var first = [UInt8](repeating: 0, count: 16 * 1024)
            let n = first.withUnsafeMutableBytes { read(client, $0.baseAddress, $0.count) }
            guard n > 0 else { close(client); return }
            let sema = DispatchSemaphore(value: 0)
            var remote: Int32 = -1
            Task {
                remote = (try? await open()) ?? -1
                sema.signal()
            }
            sema.wait()
            guard remote >= 0, Self.writeAll(remote, first, n) else {
                close(client)
                if remote >= 0 { close(remote) }
                return
            }
            Self.splice(client, remote)
        }
    }

    private static func writeAll(_ fd: Int32, _ buf: UnsafeRawPointer, _ count: Int) -> Bool {
        var off = 0
        while off < count {
            let w = write(fd, buf + off, count - off)
            if w < 0, errno == EINTR { continue }
            guard w > 0 else { return false }
            off += w
        }
        return true
    }

    private static func writeAll(_ fd: Int32, _ bytes: [UInt8], _ count: Int) -> Bool {
        bytes.withUnsafeBytes { writeAll(fd, $0.baseAddress!, count) }
    }

    /// Copies both ways until both sides are done, then closes both.
    private static func splice(_ a: Int32, _ b: Int32) {
        let group = DispatchGroup()
        for (from, to) in [(a, b), (b, a)] {
            group.enter()
            Thread.detachNewThread {
                var buf = [UInt8](repeating: 0, count: 64 * 1024)
                while true {
                    let n = buf.withUnsafeMutableBytes { read(from, $0.baseAddress, $0.count) }
                    if n < 0, errno == EINTR { continue }
                    guard n > 0, writeAll(to, buf, n) else { break }
                }
                shutdown(to, SHUT_WR)
                shutdown(from, SHUT_RD)
                group.leave()
            }
        }
        group.wait()
        close(a)
        close(b)
    }
}
