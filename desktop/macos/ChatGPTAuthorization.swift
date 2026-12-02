import Foundation
import Security

struct ChatGPTAuthorization: Sendable {
    let attempt: DesktopOAuthAttempt
    let hostID: String
    let issuedClientID: String?
    let email: String?
    let idTokenHint: String?
    let requestConsent: Bool

    struct Reply: Sendable {
        let code: String
        let clientID: String
        let redirect: URL
    }

    func url(redirect: URL) throws -> URL {
        var components = URLComponents(url: ChatGPTPlanClient.authorize, resolvingAgainstBaseURL: false)!
        var query = [
            "client_id": issuedClientID ?? "dynamic_agent_client", "ext_agent_host_id": hostID,
            "response_type": "code", "redirect_uri": redirect.absoluteString,
            "scope": ChatGPTPlanClient.scopes, "resource": ChatGPTPlanClient.resource, "state": attempt.state,
            "nonce": attempt.nonce, "code_challenge_method": "S256", "code_challenge": attempt.challenge
        ]
        if issuedClientID == nil {
            query["agent_name_hint"] = "mdPress"
        } else {
            query["id_token_hint"] = idTokenHint
            query["login_hint"] = email
            if requestConsent { query["prompt"] = "consent" }
        }
        components.percentEncodedQuery = ChatGPTPlanClient.formEncode(query)
        guard let url = components.url else { throw ChatGPTPlanIssue.callback }
        return url
    }

    func reply(from callback: URLComponents) throws -> Reply? {
        guard let rows = callback.queryItems else { return nil }
        let fields = Dictionary(grouping: rows, by: \.name)
        guard fields["state"]?.count == 1, fields["state"]?.first?.value == attempt.state else { return nil }
        guard fields.values.allSatisfy({ $0.count == 1 }) else { throw ChatGPTPlanIssue.callback }
        if let error = fields["error"]?.first?.value {
            throw error == "access_denied" ? ChatGPTPlanIssue.denied : ChatGPTPlanIssue.callback
        }

        let returnedID = fields["client_id"]?.first?.value
        guard let clientID = returnedID ?? issuedClientID, clientID != "dynamic_agent_client",
              issuedClientID == nil || clientID == issuedClientID,
              (1...512).contains(clientID.count),
              clientID.utf8.allSatisfy({ Self.clientIDBytes.contains($0) }),
              let code = fields["code"]?.first?.value, (1...8_192).contains(code.utf8.count),
              code.utf8.allSatisfy({ (33...126).contains($0) }) else { throw ChatGPTPlanIssue.callback }
        var redirect = callback
        redirect.queryItems = nil
        guard let url = redirect.url else { throw ChatGPTPlanIssue.callback }
        return Reply(code: code, clientID: clientID, redirect: url)
    }

    private static let clientIDBytes = Set("ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-._~".utf8)
}

struct ChatGPTIdentity: Codable, Sendable {
    let subject: String
    let email: String?

    static func verify(_ token: String, keys: Data, clientID: String, nonce: String, now: Date = .now) throws -> Self {
        struct Header: Decodable { let alg: String; let kid: String }
        struct Claims: Decodable {
            let iss: String
            let aud: Audience
            let azp: String?
            let sub: String
            let email: String?
            let nonce: String
            let exp: TimeInterval
            let nbf: TimeInterval?
        }
        struct Audience: Decodable {
            let values: [String]
            init(from decoder: Decoder) throws {
                let data = try decoder.singleValueContainer()
                if let value = try? data.decode(String.self) { values = [value] }
                else { values = try data.decode([String].self) }
            }
        }
        struct Keys: Decodable {
            struct Key: Decodable {
                let kid: String
                let kty: String
                let use: String?
                let alg: String?
                let n: String?
                let e: String?
            }
            let keys: [Key]
        }

        let parts = token.split(separator: ".", omittingEmptySubsequences: false)
        let json = JSONDecoder()
        guard token.utf8.count <= 32_768, parts.count == 3,
              let headerData = base64URL(parts[0]), let payload = base64URL(parts[1]),
              let signature = base64URL(parts[2]),
              let header = try? json.decode(Header.self, from: headerData), header.alg == "RS256",
              let jwks = try? json.decode(Keys.self, from: keys),
              let match = jwks.keys.first(where: {
                  $0.kid == header.kid && $0.kty == "RSA" && ($0.use == nil || $0.use == "sig")
                      && ($0.alg == nil || $0.alg == "RS256")
              }), let n = match.n.flatMap({ base64URL($0[...]) }),
              let e = match.e.flatMap({ base64URL($0[...]) }),
              let key = rsaKey(modulus: n, exponent: e),
              SecKeyVerifySignature(key, .rsaSignatureMessagePKCS1v15SHA256,
                                    Data((parts[0] + "." + parts[1]).utf8) as CFData, signature as CFData, nil),
              let claims = try? json.decode(Claims.self, from: payload),
              claims.iss == ChatGPTPlanClient.issuer,
              claims.aud.values.contains(clientID),
              claims.aud.values.count == 1 || claims.azp == clientID,
              claims.azp == nil || claims.azp == clientID,
              claims.nonce == nonce, claims.exp.isFinite, claims.exp > now.timeIntervalSince1970,
              (claims.nbf ?? 0) <= now.timeIntervalSince1970 + 60,
              !claims.sub.isEmpty, claims.sub.utf8.count <= 4_096 else {
            throw ChatGPTPlanIssue.identity
        }
        return ChatGPTIdentity(subject: claims.sub, email: claims.email)
    }

    private static func base64URL(_ text: Substring) -> Data? {
        guard !text.isEmpty, text.utf8.allSatisfy({
            (65...90).contains($0) || (97...122).contains($0) || (48...57).contains($0) || $0 == 45 || $0 == 95
        }) else { return nil }
        let base64 = text.replacingOccurrences(of: "-", with: "+").replacingOccurrences(of: "_", with: "/")
        return Data(base64Encoded: base64 + String(repeating: "=", count: (4 - base64.count % 4) % 4))
    }

    private static func rsaKey(modulus: Data, exponent: Data) -> SecKey? {
        guard (256...1_024).contains(modulus.count), (1...8).contains(exponent.count),
              modulus.first != 0, exponent.first != 0 else { return nil }
        let integers = derInteger(modulus) + derInteger(exponent)
        let pkcs1 = der(0x30, integers)
        let attributes: [String: Any] = [
            kSecAttrKeyType as String: kSecAttrKeyTypeRSA, kSecAttrKeyClass as String: kSecAttrKeyClassPublic
        ]
        return SecKeyCreateWithData(pkcs1 as CFData, attributes as CFDictionary, nil)
    }

    private static func derInteger(_ value: Data) -> Data {
        der(0x02, value[0] >= 0x80 ? Data([0]) + value : value)
    }

    private static func der(_ tag: UInt8, _ value: Data) -> Data {
        let length = value.count
        switch length {
        case 0..<128: return Data([tag, UInt8(length)]) + value
        case 128..<256: return Data([tag, 0x81, UInt8(length)]) + value
        default: return Data([tag, 0x82, UInt8(length >> 8), UInt8(length & 0xff)]) + value
        }
    }
}
