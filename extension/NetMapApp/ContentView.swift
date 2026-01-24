import SwiftUI

struct ContentView: View {
    @StateObject private var extensionManager = ExtensionManager()

    var body: some View {
        VStack(spacing: 20) {
            Text("NetMap Filter")
                .font(.largeTitle)
                .fontWeight(.bold)

            Text("Network Extension Manager")
                .font(.subheadline)
                .foregroundColor(.secondary)

            Divider()

            HStack {
                Circle()
                    .fill(extensionManager.isInstalled ? Color.green : Color.red)
                    .frame(width: 12, height: 12)
                Text(extensionManager.statusMessage)
                    .font(.body)
            }

            HStack(spacing: 16) {
                Button("Install Extension") {
                    extensionManager.install()
                }
                .disabled(extensionManager.isInstalled)

                Button("Remove Extension") {
                    extensionManager.remove()
                }
                .disabled(!extensionManager.isInstalled)
            }

            if let error = extensionManager.errorMessage {
                Text(error)
                    .font(.caption)
                    .foregroundColor(.red)
                    .multilineTextAlignment(.center)
            }

            Divider()

            Text("The extension filters network traffic based on\nrules configured via the NetMap CLI.")
                .font(.caption)
                .foregroundColor(.secondary)
                .multilineTextAlignment(.center)
        }
        .padding(40)
        .frame(width: 400, height: 320)
    }
}
