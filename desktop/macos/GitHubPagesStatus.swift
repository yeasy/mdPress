import Foundation

enum GitHubPagesStatus {
    struct Site: Decodable, Sendable {
        let status: String?
        let buildType: String?
        private let address: String?

        var url: URL? {
            guard let address, let url = URL(string: address), url.scheme == "https", url.host != nil,
                  url.user == nil, url.password == nil else { return nil }
            return url
        }

        enum CodingKeys: String, CodingKey {
            case status
            case buildType = "build_type"
            case address = "html_url"
        }
    }

    struct Run: Decodable, Sendable {
        let id: Int64
        let status: String
        let conclusion: String?
        let event: String?
    }

    struct Summary: Sendable {
        let site: Site?
        let run: Run?
    }

    private struct Runs: Decodable {
        let workflowRuns: [Run]

        enum CodingKeys: String, CodingKey { case workflowRuns = "workflow_runs" }
    }

    enum Issue: LocalizedError {
        case unavailable
        case status(Int)

        var errorDescription: String? {
            switch self {
            case .unavailable:
                words("Couldn’t read public GitHub status. Open the repository in your browser to check it.",
                      "无法读取 GitHub 公开状态，请在浏览器中打开仓库查看。")
            case .status(let code):
                words("GitHub status is unavailable (HTTP \(code)). Open the repository in your browser to check it.",
                      "GitHub 状态不可用（HTTP \(code)），请在浏览器中打开仓库查看。")
            }
        }
    }

    static func load(remote: GitHubPagesPublishing.Remote, branch: String?, workflow: String = GitHubPagesPublishing.fileName,
                     using configuration: URLSessionConfiguration = .ephemeral) async throws -> Summary {
        let repo = URL(string: "https://api.github.com/repos/")!
            .appendingPathComponent(remote.owner).appendingPathComponent(remote.repository)
        guard !workflow.contains("/"), !workflow.isEmpty else { throw Issue.unavailable }
        let runs = repo.appendingPathComponent("actions/workflows")
            .appendingPathComponent(workflow).appendingPathComponent("runs")
        var query = URLComponents(url: runs, resolvingAgainstBaseURL: false)!
        var fields = [URLQueryItem(name: "per_page", value: "1")]
        if let branch, !branch.isEmpty { fields.append(URLQueryItem(name: "branch", value: branch)) }
        query.queryItems = fields
        // A branch can contain a literal plus. GitHub parses query values as form data.
        query.percentEncodedQuery = query.percentEncodedQuery?.replacingOccurrences(of: "+", with: "%2B")
        guard let runsURL = query.url else { throw Issue.unavailable }

        let settings = configuration.copy() as! URLSessionConfiguration
        settings.httpAdditionalHeaders = nil
        settings.httpShouldSetCookies = false
        settings.httpCookieStorage = nil
        settings.urlCredentialStorage = nil
        settings.urlCache = nil
        settings.timeoutIntervalForResource = 15
        let session = URLSession(configuration: settings, delegate: AIRequestDelegate(), delegateQueue: nil)
        defer { session.invalidateAndCancel() }

        async let site: Site? = read(repo.appendingPathComponent("pages"), using: session)
        async let listing: Runs? = read(runsURL, using: session)
        return try await Summary(site: site, run: listing?.workflowRuns.first)
    }

    private static func read<Value: Decodable>(_ url: URL, using session: URLSession) async throws -> Value? {
        var request = URLRequest(url: url, cachePolicy: .reloadIgnoringLocalCacheData, timeoutInterval: 12)
        request.httpMethod = "GET"
        request.setValue("application/vnd.github+json", forHTTPHeaderField: "Accept")
        request.setValue("2026-03-10", forHTTPHeaderField: "X-GitHub-Api-Version")
        do {
            let (bytes, response) = try await session.bytes(for: request)
            guard let status = (response as? HTTPURLResponse)?.statusCode else { throw Issue.unavailable }
            if status == 404 { return nil }
            guard status == 200 else { throw Issue.status(status) }
            var data = Data()
            for try await byte in bytes {
                guard data.count < 256 * 1024 else { throw Issue.unavailable }
                data.append(byte)
            }
            return try JSONDecoder().decode(Value.self, from: data)
        } catch let issue as Issue {
            throw issue
        } catch {
            try Task.checkCancellation()
            throw Issue.unavailable
        }
    }
}
