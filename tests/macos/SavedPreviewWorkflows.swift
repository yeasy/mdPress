import Foundation

@main
struct SavedPreviewWorkflows {
    @MainActor
    static func main() async throws {
        let scratch = FileManager.default.temporaryDirectory
            .appendingPathComponent("mdpress-saved-\(UUID())", isDirectory: true)
        try FileManager.default.createDirectory(at: scratch, withIntermediateDirectories: false,
                                                attributes: [.posixPermissions: 0o700])
        defer { try? FileManager.default.removeItem(at: scratch) }
        // Keep this check's books and previews away from the reader's own.
        for (name, folder) in [("CFFIXED_USER_HOME", "home"), ("MDPRESS_CACHE_DIR", "cache")] {
            let url = scratch.appendingPathComponent(folder, isDirectory: true)
            try FileManager.default.createDirectory(at: url, withIntermediateDirectories: false,
                                                    attributes: [.posixPermissions: 0o700])
            setenv(name, url.path, 1)
        }
        try await verifySavedPreviewOpening(in: scratch)
        print("Saved preview workflows passed")
    }
}
