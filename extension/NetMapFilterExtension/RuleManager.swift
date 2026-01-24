import Foundation
import os.log

struct RuleVerdict {
    let action: String // "ALLOW" or "DROP"
    let ruleID: String?
}

class RuleManager {
    private let logger = Logger(subsystem: "io.iraven.netmap.filter", category: "rules")
    private var ruleSet: RuleSet?
    private var fileWatcher: DispatchSourceFileSystemObject?
    private let queue = DispatchQueue(label: "io.iraven.netmap.rules")

    init() {
        loadRules()
    }

    func startWatching() {
        guard let url = NetMapConstants.rulesFileURL else { return }

        let fd = open(url.path, O_EVTONLY)
        guard fd >= 0 else {
            logger.warning("Could not open rules file for watching")
            return
        }

        let source = DispatchSource.makeFileSystemObjectSource(
            fileDescriptor: fd,
            eventMask: [.write, .rename],
            queue: queue
        )

        source.setEventHandler { [weak self] in
            self?.loadRules()
        }

        source.setCancelHandler {
            close(fd)
        }

        source.resume()
        fileWatcher = source
        logger.info("Watching rules file for changes")
    }

    func stopWatching() {
        fileWatcher?.cancel()
        fileWatcher = nil
    }

    func evaluate(appIdentifier: String, countryCode: String) -> RuleVerdict {
        guard let ruleSet = ruleSet, ruleSet.enforcement else {
            return RuleVerdict(action: "ALLOW", ruleID: nil)
        }

        for rule in ruleSet.rules {
            guard matchesApp(ruleApp: rule.appIdentifier, flowApp: appIdentifier) else {
                continue
            }

            let countryInList = rule.countries.contains(countryCode)

            switch rule.mode {
            case "ALLOW_ONLY":
                if countryInList {
                    return RuleVerdict(action: "ALLOW", ruleID: rule.id)
                }
                return RuleVerdict(action: "DROP", ruleID: rule.id)

            case "DENY_LIST":
                if countryInList {
                    return RuleVerdict(action: "DROP", ruleID: rule.id)
                }
                return RuleVerdict(action: "ALLOW", ruleID: rule.id)

            default:
                continue
            }
        }

        // Global default
        return RuleVerdict(action: ruleSet.globalDefault, ruleID: nil)
    }

    private func loadRules() {
        guard let url = NetMapConstants.rulesFileURL else {
            logger.warning("Rules file URL not available")
            return
        }

        do {
            let data = try Data(contentsOf: url)
            let decoder = JSONDecoder()
            decoder.dateDecodingStrategy = .iso8601
            ruleSet = try decoder.decode(RuleSet.self, from: data)
            logger.info("Loaded rule set v\(self.ruleSet?.version ?? 0) with \(self.ruleSet?.rules.count ?? 0) rules")
        } catch {
            logger.error("Failed to load rules: \(error.localizedDescription)")
        }
    }

    private func matchesApp(ruleApp: String, flowApp: String) -> Bool {
        if ruleApp == "*" { return true }
        return ruleApp == flowApp
    }
}
