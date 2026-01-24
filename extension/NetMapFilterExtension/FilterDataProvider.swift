import NetworkExtension
import os.log

class FilterDataProvider: NEFilterDataProvider {
    private let logger = Logger(subsystem: "io.iraven.netmap.filter", category: "filter")
    private var ruleManager: RuleManager?
    private var geoIPLookup: GeoIPLookup?
    private var eventReporter: EventReporter?

    override func startFilter(completionHandler: @escaping (Error?) -> Void) {
        logger.info("Starting NetMap filter")

        // Initialize rule manager
        ruleManager = RuleManager()
        ruleManager?.startWatching()

        // Initialize GeoIP
        if let geoIPURL = NetMapConstants.geoIPFileURL {
            geoIPLookup = GeoIPLookup(databasePath: geoIPURL.path)
        }

        // Initialize event reporter
        if let socketURL = NetMapConstants.eventsSocketURL {
            eventReporter = EventReporter(socketPath: socketURL.path)
            eventReporter?.connect()
        }

        completionHandler(nil)
    }

    override func stopFilter(with reason: NEProviderStopReason, completionHandler: @escaping () -> Void) {
        logger.info("Stopping NetMap filter, reason: \(String(describing: reason))")
        ruleManager?.stopWatching()
        eventReporter?.disconnect()
        completionHandler()
    }

    override func handleNewFlow(_ flow: NEFilterFlow) -> NEFilterNewFlowVerdict {
        guard let socketFlow = flow as? NEFilterSocketFlow,
              let remote = socketFlow.remoteEndpoint as? NWHostEndpoint else {
            return .allow()
        }

        let remoteIP = remote.hostname
        let remotePort = UInt16(remote.port) ?? 0

        // Get app identifier from audit token
        let appIdentifier = flow.sourceAppAuditToken.map { auditTokenToBundleID($0) } ?? "unknown"
        let appName = appIdentifier.components(separatedBy: ".").last ?? appIdentifier

        // Determine protocol
        let proto: String
        switch socketFlow.socketProtocol {
        case 6: proto = "TCP"
        case 17: proto = "UDP"
        default: return .allow()
        }

        // GeoIP lookup
        let country = geoIPLookup?.lookup(ip: remoteIP) ?? "XX"

        // Skip private/unknown
        if country == "XX" || country == "LO" {
            return .allow()
        }

        // Evaluate rule
        guard let ruleManager = ruleManager else {
            return .allow()
        }

        let verdict = ruleManager.evaluate(appIdentifier: appIdentifier, countryCode: country)

        // Report event
        let event = ExtensionEvent(
            timestamp: Date(),
            flowID: flow.identifier.uuidString,
            appIdentifier: appIdentifier,
            appName: appName,
            remoteIP: remoteIP,
            remotePort: remotePort,
            localPort: 0,
            protocolType: proto,
            country: country,
            action: verdict.action,
            ruleID: verdict.ruleID
        )
        eventReporter?.report(event: event)

        // Return verdict
        if verdict.action == "DROP" {
            logger.info("Blocking \(appName) -> \(remoteIP):\(remotePort) (\(country))")
            return .drop()
        }

        return .allow()
    }

    private func auditTokenToBundleID(_ token: Data) -> String {
        // In a real implementation, resolve audit token to bundle ID
        // via SecCode/SecCodeCopyGuestWithAttributes
        return "unknown"
    }
}
