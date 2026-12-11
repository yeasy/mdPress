package readerai

import (
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"slices"
	"strings"
	"time"
	"unicode"
)

type chatGPTSigningKeys struct {
	Keys []struct {
		ID        string `json:"kid"`
		Type      string `json:"kty"`
		Use       string `json:"use"`
		Algorithm string `json:"alg"`
		Modulus   string `json:"n"`
		Exponent  string `json:"e"`
	} `json:"keys"`
}

type chatGPTIdentity struct {
	Subject string
	Email   string
}

func (keys chatGPTSigningKeys) verify(token, clientID, nonce string, now time.Time) (chatGPTIdentity, error) {
	invalid := chatGPTFailure("identity", 0)
	if len(token) > 32768 {
		return chatGPTIdentity{}, invalid
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return chatGPTIdentity{}, invalid
	}
	header, err := chatGPTDecodeSegment(parts[0])
	if err != nil {
		return chatGPTIdentity{}, invalid
	}
	var signedWith struct {
		ID        string   `json:"kid"`
		Algorithm string   `json:"alg"`
		Critical  []string `json:"crit"`
		Base64    *bool    `json:"b64"`
	}
	if json.Unmarshal(header, &signedWith) != nil || signedWith.Algorithm != "RS256" || signedWith.ID == "" ||
		len(signedWith.Critical) != 0 || (signedWith.Base64 != nil && !*signedWith.Base64) {
		return chatGPTIdentity{}, invalid
	}
	key := keys.signingKey(signedWith.ID)
	signature, err := chatGPTDecodeSegment(parts[2])
	if err != nil || key == nil {
		return chatGPTIdentity{}, invalid
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if rsa.VerifyPKCS1v15(key, crypto.SHA256, digest[:], signature) != nil {
		return chatGPTIdentity{}, invalid
	}

	payload, err := chatGPTDecodeSegment(parts[1])
	if err != nil {
		return chatGPTIdentity{}, invalid
	}
	var claims struct {
		Issuer    string          `json:"iss"`
		Audience  chatGPTAudience `json:"aud"`
		Party     string          `json:"azp"`
		Subject   string          `json:"sub"`
		Nonce     string          `json:"nonce"`
		ExpiresAt float64         `json:"exp"`
		NotBefore float64         `json:"nbf"`
		Email     string          `json:"email"`
	}
	clock := float64(now.Unix())
	if json.Unmarshal(payload, &claims) != nil || claims.Issuer != chatGPTIssuer ||
		!slices.Contains(claims.Audience, clientID) || (len(claims.Audience) > 1 && claims.Party != clientID) ||
		(claims.Party != "" && claims.Party != clientID) ||
		nonce == "" || subtle.ConstantTimeCompare([]byte(claims.Nonce), []byte(nonce)) != 1 ||
		claims.ExpiresAt <= clock || claims.NotBefore > clock+60 ||
		claims.Subject == "" || len(claims.Subject) > 4096 {
		return chatGPTIdentity{}, invalid
	}
	email := claims.Email
	if len(email) > 320 || strings.ContainsFunc(email, unicode.IsControl) {
		email = ""
	}
	return chatGPTIdentity{Subject: claims.Subject, Email: email}, nil
}

func (keys chatGPTSigningKeys) signingKey(id string) *rsa.PublicKey {
	var result *rsa.PublicKey
	for _, key := range keys.Keys {
		if key.ID != id || key.Type != "RSA" || (key.Use != "" && key.Use != "sig") ||
			(key.Algorithm != "" && key.Algorithm != "RS256") {
			continue
		}
		modulus, nErr := chatGPTDecodeSegment(key.Modulus)
		exponent, eErr := chatGPTDecodeSegment(key.Exponent)
		if result != nil || nErr != nil || eErr != nil || len(modulus) < 256 || len(modulus) > 1024 ||
			len(exponent) < 1 || len(exponent) > 4 || modulus[0] == 0 || exponent[0] == 0 {
			return nil
		}
		n := new(big.Int).SetBytes(modulus)
		e := new(big.Int).SetBytes(exponent).Uint64()
		if n.BitLen() < 2048 || n.Bit(0) != 1 || e < 3 || e > 1<<31-1 || e%2 != 1 {
			return nil
		}
		result = &rsa.PublicKey{N: n, E: int(e)}
	}
	return result
}

func chatGPTDecodeSegment(value string) ([]byte, error) {
	if value == "" || strings.ContainsAny(value, "\r\n") {
		return nil, chatGPTFailure("identity", 0)
	}
	return base64.RawURLEncoding.Strict().DecodeString(value)
}

type chatGPTAudience []string

func (a *chatGPTAudience) UnmarshalJSON(raw []byte) error {
	var one string
	if json.Unmarshal(raw, &one) == nil {
		*a = []string{one}
		return nil
	}
	return json.Unmarshal(raw, (*[]string)(a))
}
