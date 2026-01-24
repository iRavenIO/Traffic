import Foundation

enum NetMapConstants {
    static let appGroupID = "group.io.iraven.netmap"
    static let rulesFileName = "rules.json"
    static let geoIPFileName = "GeoLite2-City.mmdb"
    static let eventsSocketName = "events.sock"

    static var containerURL: URL? {
        FileManager.default.containerURL(forSecurityApplicationGroupIdentifier: appGroupID)
    }

    static var rulesFileURL: URL? {
        containerURL?.appendingPathComponent(rulesFileName)
    }

    static var geoIPFileURL: URL? {
        containerURL?.appendingPathComponent(geoIPFileName)
    }

    static var eventsSocketURL: URL? {
        containerURL?.appendingPathComponent(eventsSocketName)
    }
}
