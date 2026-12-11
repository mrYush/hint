import Foundation
import FSKit

if #available(macOS 15.4, *) {
    // macFUSE uses local volumes on macOS 15 and defaults to non-local volumes on macOS 26.
    let bundleID: String
    if #available(macOS 26, *) {
        bundleID = "io.macfuse.app.fsmodule.macfuse"
    } else {
        bundleID = "io.macfuse.app.fsmodule.macfuse-local"
    }
    do {
        let modules = try await FSClient.shared.installedExtensions
        print("FSKit returned \(modules.count) modules for the runner user:")
        for module in modules.sorted(by: { $0.bundleIdentifier < $1.bundleIdentifier }) {
            print("  \(module.bundleIdentifier) enabled=\(module.isEnabled)")
        }
        let matches = modules.filter { $0.bundleIdentifier == bundleID }
        guard !matches.isEmpty else {
            print("FSKit cannot find \(bundleID) for the runner user. Check the macFUSE installation.")
            exit(1)
        }
        guard matches.contains(where: { $0.isEnabled }) else {
            print("FSKit reports \(bundleID) disabled. Enable it in File System Extensions for the runner user.")
            exit(1)
        }
        print("FSKit reports \(bundleID) enabled.")
    } catch {
        print("Unable to query installed FSKit extensions: \(error)")
        exit(1)
    }
} else {
    print("The macFUSE FSKit backend requires macOS 15.4 or newer.")
    exit(1)
}
