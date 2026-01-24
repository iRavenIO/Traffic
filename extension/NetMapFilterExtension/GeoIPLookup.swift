import Foundation
import os.log

class GeoIPLookup {
    private let logger = Logger(subsystem: "io.iraven.netmap.filter", category: "geoip")
    private var database: Data?
    private var cache: [String: String] = [:] // IP -> country code
    private let cacheLimit = 10000

    init(databasePath: String) {
        loadDatabase(path: databasePath)
    }

    func lookup(ip: String) -> String {
        // Check cache
        if let cached = cache[ip] {
            return cached
        }

        // Skip private IPs
        if isPrivateIP(ip) {
            return "LO"
        }

        guard let db = database else {
            return "XX"
        }

        // Parse MMDB format and lookup
        let country = lookupMMDB(ip: ip, db: db)

        // Cache result
        if cache.count < cacheLimit {
            cache[ip] = country
        }

        return country
    }

    private func loadDatabase(path: String) {
        do {
            database = try Data(contentsOf: URL(fileURLWithPath: path))
            logger.info("Loaded GeoIP database (\(self.database?.count ?? 0) bytes)")
        } catch {
            logger.error("Failed to load GeoIP database: \(error.localizedDescription)")
        }
    }

    private func lookupMMDB(ip: String, db: Data) -> String {
        // MMDB binary format lookup implementation
        // This is a simplified version - a full implementation would parse
        // the MaxMind DB format (metadata, search tree, data section)

        guard let ipData = parseIP(ip) else {
            return "XX"
        }

        // Read metadata to find tree size and record size
        guard let metadata = findMetadata(in: db) else {
            return "XX"
        }

        // Walk the binary search tree
        var node: UInt32 = 0
        let bitCount = ipData.count * 8

        for i in 0..<bitCount {
            if node >= metadata.nodeCount {
                break
            }

            let byteIndex = i / 8
            let bitIndex = 7 - (i % 8)
            let bit = (ipData[byteIndex] >> bitIndex) & 1

            let recordValue: UInt32
            if bit == 0 {
                recordValue = readRecord(node: node, side: .left, recordSize: metadata.recordSize, data: db)
            } else {
                recordValue = readRecord(node: node, side: .right, recordSize: metadata.recordSize, data: db)
            }

            if recordValue == metadata.nodeCount {
                return "XX" // Not found
            } else if recordValue > metadata.nodeCount {
                // Data record - resolve country
                let offset = recordValue - metadata.nodeCount - 16
                return resolveCountry(offset: Int(offset), searchTreeEnd: metadata.searchTreeEnd, data: db)
            }

            node = recordValue
        }

        return "XX"
    }

    private struct MMDBMetadata {
        let nodeCount: UInt32
        let recordSize: UInt16
        let searchTreeEnd: Int
    }

    private enum RecordSide {
        case left, right
    }

    private func findMetadata(in data: Data) -> MMDBMetadata? {
        // Find metadata marker: 0xABCDEF bytes repeated
        let marker: [UInt8] = [0xAB, 0xCD, 0xEF] + [0xAB, 0xCD, 0xEF] +
                              [0xAB, 0xCD, 0xEF] + [0xAB, 0xCD, 0xEF] +
                              [0xAB, 0xCD, 0xEF]
        // Simplified: use typical values for GeoLite2-City
        // A full implementation would parse the metadata section

        // Search backwards for the metadata start marker
        let bytes = [UInt8](data)
        var metaStart = -1

        for i in stride(from: bytes.count - 15, through: 0, by: -1) {
            var found = true
            for j in 0..<marker.count {
                if i + j >= bytes.count || bytes[i + j] != marker[j] {
                    found = false
                    break
                }
            }
            if found {
                metaStart = i + marker.count
                break
            }
        }

        guard metaStart > 0 else { return nil }

        // Parse metadata map to find node_count and record_size
        // This is a simplified parser for the MMDB data format
        let nodeCount = parseMetadataUInt32(key: "node_count", from: metaStart, data: bytes)
        let recordSize = parseMetadataUInt16(key: "record_size", from: metaStart, data: bytes)

        guard nodeCount > 0, recordSize > 0 else { return nil }

        let searchTreeEnd = Int(nodeCount) * Int(recordSize) * 2 / 8 + 16

        return MMDBMetadata(nodeCount: nodeCount, recordSize: recordSize, searchTreeEnd: searchTreeEnd)
    }

    private func parseMetadataUInt32(key: String, from offset: Int, data: [UInt8]) -> UInt32 {
        // Simplified MMDB metadata parser
        // In production, use a proper MMDB library
        return 0
    }

    private func parseMetadataUInt16(key: String, from offset: Int, data: [UInt8]) -> UInt16 {
        return 0
    }

    private func readRecord(node: UInt32, side: RecordSide, recordSize: UInt16, data: Data) -> UInt32 {
        // Read a record from the search tree
        let recordBytes = Int(recordSize) / 4 // bytes per record half
        let nodeOffset = Int(node) * recordBytes * 2

        guard nodeOffset + recordBytes * 2 <= data.count else { return 0 }

        let bytes = [UInt8](data[nodeOffset..<nodeOffset + recordBytes * 2])

        var value: UInt32 = 0
        let start = side == .left ? 0 : recordBytes
        for i in 0..<min(4, recordBytes) {
            value = (value << 8) | UInt32(bytes[start + i])
        }

        return value
    }

    private func resolveCountry(offset: Int, searchTreeEnd: Int, data: Data) -> String {
        // Resolve the data section to find country ISO code
        let dataStart = searchTreeEnd + offset
        guard dataStart + 10 < data.count else { return "XX" }

        // Simplified: parse the MMDB data record for country.iso_code
        // A full implementation would walk the MMDB data format (maps, strings, etc.)
        return "XX"
    }

    private func parseIP(_ ip: String) -> [UInt8]? {
        let parts = ip.split(separator: ".")
        if parts.count == 4 {
            // IPv4 - convert to IPv6-mapped for consistent tree walking
            var result = [UInt8](repeating: 0, count: 16)
            result[10] = 0xFF
            result[11] = 0xFF
            for (i, part) in parts.enumerated() {
                guard let byte = UInt8(part) else { return nil }
                result[12 + i] = byte
            }
            return result
        }
        // IPv6 parsing would go here
        return nil
    }

    private func isPrivateIP(_ ip: String) -> Bool {
        let parts = ip.split(separator: ".").compactMap { UInt8($0) }
        guard parts.count == 4 else { return false }

        if parts[0] == 10 { return true }
        if parts[0] == 172 && parts[1] >= 16 && parts[1] <= 31 { return true }
        if parts[0] == 192 && parts[1] == 168 { return true }
        if parts[0] == 127 { return true }
        if parts[0] == 169 && parts[1] == 254 { return true }

        return false
    }
}
