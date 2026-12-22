package commandcode

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"unicode/utf8"

	"github.com/MoreCsharp/OCcodeBridge/internal/vendors"
)

// sessionIDLength is how many hex characters of the digest become a derived
// session id: 128 bits, printable ASCII and well under CommandCode's 256 byte cap.
const sessionIDLength = 32

// maxSessionIDLength is CommandCode's documented upper bound for
// CommandCode-Session-Id (printable ASCII, 1..256 characters).
const maxSessionIDLength = 256

// sessionPartLimit caps each prompt excerpt hashed into the session id at 4 KiB.
// The id must be stable per conversation, not a fingerprint of the whole prompt.
const sessionPartLimit = 4 << 10

// requestSession resolves the CommandCode-Session-Id value: the client's own
// session header when it sent one (the bridge forwards it as SessionHint),
// otherwise a stable id derived from the credential and the conversation's
// first system and user messages. Multi-turn requests keep the same id because
// those messages do not change; different conversations differ from the first
// user turn on.
func requestSession(r vendors.Request) string {
	if hint := strings.TrimSpace(r.SessionHint); hint != "" {
		if validSessionID(hint) {
			return hint
		}
		// Keep a non-conforming client hint stable per session while staying
		// within CommandCode's printable-ASCII <= 256 byte rule.
		return hashSession("hint", hint)
	}
	system, user := firstMessages(r.Payload)
	if system == "" && user == "" {
		// Nothing usable to identify the conversation. Staying deterministic per
		// credential and model keeps caching stable without merging conversations.
		return hashSession(r.Credential.ID, r.Model)
	}
	return hashSession(r.Credential.ID, system, user)
}

// validSessionID reports whether s is 1..256 printable ASCII characters.
func validSessionID(s string) bool {
	if len(s) == 0 || len(s) > maxSessionIDLength {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] > 0x7e {
			return false
		}
	}
	return true
}

// hashSession joins the parts with a separator that cannot occur in a prompt
// excerpt by accident and truncates the digest to sessionIDLength.
func hashSession(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:])[:sessionIDLength]
}

// firstMessages reads the first system (or developer) message and the first user
// message of a chat-completions payload, "{messages:[{role,content}]}".
func firstMessages(payload []byte) (system, user string) {
	if len(payload) == 0 {
		return "", ""
	}
	var body struct {
		System   json.RawMessage `json:"system"`
		Messages []struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(payload, &body); err != nil {
		return "", ""
	}
	systemFound, userFound := false, false
	for _, message := range body.Messages {
		switch strings.ToLower(strings.TrimSpace(message.Role)) {
		case "system", "developer":
			if !systemFound {
				systemFound, system = true, messageText(message.Content)
			}
		case "user":
			if !userFound {
				userFound, user = true, messageText(message.Content)
			}
		}
	}
	if !systemFound && len(body.System) > 0 {
		system = messageText(body.System)
	}
	return system, user
}

// messageText reads one message: plain string content, or the text parts of a
// parts array. Image and tool parts contribute nothing to the session id.
func messageText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var text string
	if err := json.Unmarshal(raw, &text); err == nil {
		return limitBytes(text, sessionPartLimit)
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &parts); err != nil {
		return ""
	}
	var builder strings.Builder
	for _, part := range parts {
		if part.Type != "" && part.Type != "text" && part.Type != "input_text" {
			continue
		}
		builder.WriteString(part.Text)
	}
	return limitBytes(builder.String(), sessionPartLimit)
}

// limitBytes truncates s to at most n bytes without splitting a UTF-8 sequence.
func limitBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}
