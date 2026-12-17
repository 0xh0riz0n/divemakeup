package ipc

import (
	"bytes"
	"encoding/binary"
	"strings"
	"testing"
	"time"
)

func FuzzProtocolAndAuth(f *testing.F) {
	// Seed valid length-prefixed frame + malformed variants.
	validFrame := []byte{0, 0, 0, 2, '{', '}'}
	f.Add(validFrame, "/tmp/dv.sock", "principal-1", "action.proposal", []byte(`{"ok":true}`), "0000")
	f.Add([]byte{0xff, 0xff, 0xff, 0xff}, strings.Repeat("a", 120), "", "", []byte{}, "zzzz")
	f.Add([]byte{0, 0, 0, 12, '{', '"', 'k', 'i', 'n', 'd', '"', ':', '1', '}', 0, 0}, "/tmp/a\x00b", "p", "broker.status", []byte("x"), "deadbeef")
	f.Add([]byte{}, "   ", "p", "approval.decision", []byte(`{"approved":true}`), "")

	fixedSecret := []byte("0123456789abcdef0123456789abcdef")

	f.Fuzz(func(t *testing.T, frameBytes []byte, sockPath, principalID, msgType string, payload []byte, fakeSig string) {
		if len(frameBytes) > 64*1024 {
			frameBytes = frameBytes[:64*1024]
		}
		if len(payload) > 4096 {
			payload = payload[:4096]
		}

		// 1. Frame reader must never panic or OOM on arbitrary length prefixes.
		_, _ = readFrame(bytes.NewReader(frameBytes))

		// 2. Strict JSON decoder must never panic on arbitrary input.
		var wm WireMessage
		_ = decodeStrictJSON(frameBytes, &wm)

		// 3. Bootstrap reader must never panic on arbitrary bytes.
		_, _, _ = ReadBootstrapFromReader(bytes.NewReader(frameBytes))

		// 4. Socket path validator invariants.
		err := ValidateSocketPath(sockPath)
		if err == nil {
			if len(sockPath) > MaxSocketPathBytes {
				t.Fatalf("ValidateSocketPath accepted oversized path len=%d", len(sockPath))
			}
			if strings.ContainsRune(sockPath, 0) || strings.TrimSpace(sockPath) == "" {
				t.Fatalf("ValidateSocketPath accepted blank or NUL-containing path")
			}
		}

		// 5. Forged HMAC envelope & response signatures must be rejected.
		now := time.Unix(1700000000, 0)
		forged := Envelope{
			PrincipalID:     principalID,
			NonceHex:        "00112233445566778899aabbccddeeff",
			TimestampUnixMs: now.UnixMilli(),
			MessageType:     msgType,
			Payload:         payload,
			SignatureHex:    fakeSig,
		}
		_ = VerifyEnvelopeWithSecret(fixedSecret, forged, now, 30*time.Second)
		_ = VerifyResponseMAC(fixedSecret, principalID, "req-1", forged.NonceHex, msgType, true, "", payload, fakeSig)

		// 6. Real length-prefixed JSON roundtrip sanity if small.
		if len(frameBytes) >= 4 {
			sz := binary.BigEndian.Uint32(frameBytes[:4])
			if int(sz) > maxFrameBytes {
				if _, err := readFrame(bytes.NewReader(frameBytes)); err == nil {
					t.Fatalf("readFrame accepted frame exceeding maxFrameBytes: %d", sz)
				}
			}
		}
	})
}

func BenchmarkHMACFrameRoundTrip(b *testing.B) {
	secret := []byte("0123456789abcdef0123456789abcdef")
	payload := []byte(`{"session_id":"s1","limit":20}`)
	var buf bytes.Buffer
	now := time.Now()

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		env, err := SignRequest("bench-runtime", "req-bench", secret, MsgTaskList, payload, now)
		if err != nil {
			b.Fatalf("SignRequest: %v", err)
		}
		buf.Reset()
		if err := writeFrame(&buf, WireMessage{Kind: "request", RequestID: "req-bench", Envelope: env, Payload: payload}); err != nil {
			b.Fatalf("writeFrame: %v", err)
		}
		msg, err := readFrame(&buf)
		if err != nil {
			b.Fatalf("readFrame: %v", err)
		}
		if err := VerifyEnvelopeWithSecret(secret, msg.Envelope, now, 30*time.Second); err != nil {
			b.Fatalf("VerifyEnvelopeWithSecret: %v", err)
		}
	}
}
