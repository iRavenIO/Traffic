import Foundation

struct ExtensionEvent: Codable {
    let timestamp: Date
    let flowID: String
    let appIdentifier: String
    let appName: String
    let remoteIP: String
    let remotePort: UInt16
    let localPort: UInt16
    let protocolType: String // "TCP" or "UDP"
    let country: String
    let action: String // "ALLOW" or "DROP"
    let ruleID: String?

    enum CodingKeys: String, CodingKey {
        case timestamp
        case flowID = "flow_id"
        case appIdentifier = "app_identifier"
        case appName = "app_name"
        case remoteIP = "remote_ip"
        case remotePort = "remote_port"
        case localPort = "local_port"
        case protocolType = "protocol"
        case country
        case action
        case ruleID = "rule_id"
    }
}

struct RuleSet: Codable {
    let version: Int
    let globalDefault: String // "ALLOW" or "DROP"
    let enforcement: Bool
    let rules: [CompiledRule]
    let updatedAt: Date

    enum CodingKeys: String, CodingKey {
        case version
        case globalDefault = "global_default"
        case enforcement
        case rules
        case updatedAt = "updated_at"
    }
}

struct CompiledRule: Codable {
    let id: String
    let appIdentifier: String
    let mode: String // "ALLOW_ONLY" or "DENY_LIST"
    let countries: [String]
    let priority: Int

    enum CodingKeys: String, CodingKey {
        case id
        case appIdentifier = "app_identifier"
        case mode
        case countries
        case priority
    }
}
