import Foundation
import os.log

class EventReporter {
    private let logger = Logger(subsystem: "io.iraven.netmap.filter", category: "events")
    private let socketPath: String
    private var fileHandle: FileHandle?
    private let queue = DispatchQueue(label: "io.iraven.netmap.events")
    private let encoder: JSONEncoder
    private var connected = false
    private let bufferLimit = 100
    private var pendingEvents: [ExtensionEvent] = []

    init(socketPath: String) {
        self.socketPath = socketPath
        self.encoder = JSONEncoder()
        self.encoder.dateEncodingStrategy = .iso8601
    }

    func connect() {
        queue.async { [weak self] in
            self?.doConnect()
        }
    }

    func disconnect() {
        queue.async { [weak self] in
            self?.doDisconnect()
        }
    }

    func report(event: ExtensionEvent) {
        queue.async { [weak self] in
            guard let self = self else { return }

            if !self.connected {
                // Buffer events if not connected
                if self.pendingEvents.count < self.bufferLimit {
                    self.pendingEvents.append(event)
                }
                // Try to reconnect
                self.doConnect()
                return
            }

            self.writeEvent(event)
        }
    }

    private func doConnect() {
        guard !connected else { return }

        let fd = socket(AF_UNIX, SOCK_STREAM, 0)
        guard fd >= 0 else {
            logger.debug("Could not create socket")
            return
        }

        var addr = sockaddr_un()
        addr.sun_family = sa_family_t(AF_UNIX)

        let pathBytes = socketPath.utf8CString
        guard pathBytes.count <= MemoryLayout.size(ofValue: addr.sun_path) else {
            close(fd)
            return
        }

        withUnsafeMutablePointer(to: &addr.sun_path) { ptr in
            ptr.withMemoryRebound(to: CChar.self, capacity: pathBytes.count) { dest in
                for (i, byte) in pathBytes.enumerated() {
                    dest[i] = byte
                }
            }
        }

        let result = withUnsafePointer(to: &addr) { ptr in
            ptr.withMemoryRebound(to: sockaddr.self, capacity: 1) { sockPtr in
                Foundation.connect(fd, sockPtr, socklen_t(MemoryLayout<sockaddr_un>.size))
            }
        }

        guard result == 0 else {
            close(fd)
            return
        }

        fileHandle = FileHandle(fileDescriptor: fd, closeOnDealloc: true)
        connected = true
        logger.info("Connected to event socket")

        // Flush pending events
        let pending = pendingEvents
        pendingEvents.removeAll()
        for event in pending {
            writeEvent(event)
        }
    }

    private func doDisconnect() {
        fileHandle?.closeFile()
        fileHandle = nil
        connected = false
    }

    private func writeEvent(_ event: ExtensionEvent) {
        do {
            var data = try encoder.encode(event)
            data.append(0x0A) // newline
            fileHandle?.write(data)
        } catch {
            logger.debug("Failed to encode event: \(error.localizedDescription)")
            // Connection may be broken
            connected = false
            fileHandle = nil
        }
    }
}
