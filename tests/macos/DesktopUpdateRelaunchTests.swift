import Foundation

@MainActor
func verifyDesktopUpdateRelaunch() async throws {
    let fixtureVariable = "MDPRESS_DESKTOP_RELAUNCH_TEST_DIRECTORY"
    let files = FileManager.default

    if let fixturePath = ProcessInfo.processInfo.environment[fixtureVariable] {
        let fixture = URL(fileURLWithPath: fixturePath, isDirectory: true)
        let bundle = fixture.appendingPathComponent("An App 'with spaces'.app")
        try DesktopUpdateRelaunch.schedule(for: bundle, openingWith: fixture.appendingPathComponent("fake open"))
        try Data().write(to: fixture.appendingPathComponent("scheduled"))
        try await waitForRelaunchFixture(fixture.appendingPathComponent("exit"))
        exit(EXIT_SUCCESS)
    }

    let fixture = files.temporaryDirectory.appendingPathComponent("mdpress-relaunch-\(UUID())", isDirectory: true)
    try files.createDirectory(at: fixture, withIntermediateDirectories: false)
    defer { try? files.removeItem(at: fixture) }
    let fakeOpener = fixture.appendingPathComponent("fake open")
    let bundle = fixture.appendingPathComponent("An App 'with spaces'.app")
    let opened = fixture.appendingPathComponent("opened")
    try Data("""
        #!/bin/sh
        [ "$#" -eq 2 ] && [ "$1" = -n ] || exit 1
        printf '%s' "$2" > "${0%/*}/opening"
        mv "${0%/*}/opening" "${0%/*}/opened"
        """.utf8).write(to: fakeOpener)
    try files.setAttributes([.posixPermissions: 0o700], ofItemAtPath: fakeOpener.path)

    let app = Process()
    app.executableURL = URL(fileURLWithPath: CommandLine.arguments[0]).standardizedFileURL
    var environment = ProcessInfo.processInfo.environment
    environment[fixtureVariable] = fixture.path
    app.environment = environment
    try app.run()
    defer {
        if app.isRunning { app.terminate() }
        app.waitUntilExit()
    }
    try await waitForRelaunchFixture(fixture.appendingPathComponent("scheduled"))
    try await Task.sleep(for: .milliseconds(150))
    precondition(app.isRunning && !files.fileExists(atPath: opened.path), "The helper attempted to open while mdPress was running")

    try Data().write(to: fixture.appendingPathComponent("exit"))
    try await waitForRelaunchFixture(opened)
    app.waitUntilExit()
    precondition(app.terminationStatus == 0)
    let openedPath = try String(contentsOf: opened, encoding: .utf8)
    precondition(openedPath == bundle.path, "The helper opened a different path: \(openedPath)")
}

private func waitForRelaunchFixture(_ url: URL) async throws {
    let deadline = ContinuousClock.now + .seconds(8)
    while !FileManager.default.fileExists(atPath: url.path) {
        precondition(ContinuousClock.now < deadline, "Relaunch fixture timed out waiting for \(url.lastPathComponent)")
        try await Task.sleep(for: .milliseconds(10))
    }
}
