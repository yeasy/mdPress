import Foundation

@main
struct ReaderStartupBehaviorTests {
    static func main() {
        let suite = "io.github.yeasy.mdpress.startup.tests.\(UUID())"
        let defaults = UserDefaults(suiteName: suite)!
        defer { defaults.removePersistentDomain(forName: suite) }

        precondition(ReaderStartupBehavior.current(defaults: defaults) == .resumeLastDocument)
        defaults.set(false, forKey: "resumeLastBook")
        precondition(ReaderStartupBehavior.current(defaults: defaults) == .blankTab)
        precondition(defaults.object(forKey: ReaderStartupBehavior.preference) == nil)

        for behavior in ReaderStartupBehavior.allCases {
            defaults.set(behavior.rawValue, forKey: ReaderStartupBehavior.preference)
            precondition(ReaderStartupBehavior.current(defaults: defaults) == behavior)
        }
        defaults.set("unrecognized", forKey: ReaderStartupBehavior.preference)
        defaults.set(true, forKey: "resumeLastBook")
        precondition(ReaderStartupBehavior.current(defaults: defaults) == .resumeLastDocument)
        print("Startup options and legacy preferences passed")
    }
}
