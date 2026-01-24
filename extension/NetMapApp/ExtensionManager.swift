import Foundation
import SystemExtensions
import NetworkExtension

class ExtensionManager: NSObject, ObservableObject {
    @Published var isInstalled = false
    @Published var statusMessage = "Not installed"
    @Published var errorMessage: String?

    private let extensionBundleID = "io.iraven.netmap.app.filter"

    override init() {
        super.init()
        checkStatus()
    }

    func install() {
        let request = OSSystemExtensionRequest.activationRequest(
            forExtensionWithIdentifier: extensionBundleID,
            queue: .main
        )
        request.delegate = self
        OSSystemExtensionManager.shared.submitRequest(request)
        statusMessage = "Installing..."
    }

    func remove() {
        let request = OSSystemExtensionRequest.deactivationRequest(
            forExtensionWithIdentifier: extensionBundleID,
            queue: .main
        )
        request.delegate = self
        OSSystemExtensionManager.shared.submitRequest(request)
        statusMessage = "Removing..."
    }

    private func checkStatus() {
        NEFilterManager.shared().loadFromPreferences { [weak self] error in
            DispatchQueue.main.async {
                if let error = error {
                    self?.errorMessage = error.localizedDescription
                    return
                }
                let enabled = NEFilterManager.shared().isEnabled
                self?.isInstalled = enabled
                self?.statusMessage = enabled ? "Active" : "Not installed"
            }
        }
    }

    private func enableFilter() {
        NEFilterManager.shared().loadFromPreferences { [weak self] error in
            if let error = error {
                DispatchQueue.main.async {
                    self?.errorMessage = "Load preferences failed: \(error.localizedDescription)"
                }
                return
            }

            let config = NEFilterProviderConfiguration()
            config.filterPackets = false
            config.filterSockets = true

            NEFilterManager.shared().providerConfiguration = config
            NEFilterManager.shared().isEnabled = true
            NEFilterManager.shared().localizedDescription = "NetMap Traffic Filter"

            NEFilterManager.shared().saveToPreferences { [weak self] error in
                DispatchQueue.main.async {
                    if let error = error {
                        self?.errorMessage = "Save failed: \(error.localizedDescription)"
                    } else {
                        self?.isInstalled = true
                        self?.statusMessage = "Active"
                        self?.errorMessage = nil
                    }
                }
            }
        }
    }
}

extension ExtensionManager: OSSystemExtensionRequestDelegate {
    func request(_ request: OSSystemExtensionRequest, didFinishWithResult result: OSSystemExtensionRequest.Result) {
        DispatchQueue.main.async {
            switch result {
            case .completed:
                self.enableFilter()
            case .willCompleteAfterReboot:
                self.statusMessage = "Requires reboot"
            @unknown default:
                self.statusMessage = "Unknown result"
            }
        }
    }

    func request(_ request: OSSystemExtensionRequest, didFailWithError error: Error) {
        DispatchQueue.main.async {
            self.errorMessage = error.localizedDescription
            self.statusMessage = "Failed"
        }
    }

    func requestNeedsUserApproval(_ request: OSSystemExtensionRequest) {
        DispatchQueue.main.async {
            self.statusMessage = "Awaiting approval in System Settings"
        }
    }

    func request(_ request: OSSystemExtensionRequest,
                 actionForReplacingExtension existing: OSSystemExtensionProperties,
                 withExtension ext: OSSystemExtensionProperties) -> OSSystemExtensionRequest.ReplacementAction {
        return .replace
    }
}
