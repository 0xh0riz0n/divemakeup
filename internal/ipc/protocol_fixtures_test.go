package ipc

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/web-casa/divemakeup/internal/domain"
)

type protocolFixture struct {
	Kind        string `json:"kind"`
	Role        string `json:"role"`
	Msg         string `json:"msg"`
	ExpectAllow bool   `json:"expect_allow"`
}

func TestGoldenCrossProcessProtocolFixtures(t *testing.T) {
	path := filepath.Join("..", "..", "tests", "fixtures", "protocol_fixtures.jsonl")
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open golden protocol fixtures: %v", err)
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	count := 0
	for sc.Scan() {
		line := sc.Text()
		if line == "" {
			continue
		}
		var fx protocolFixture
		if err := json.Unmarshal([]byte(line), &fx); err != nil {
			t.Fatalf("decode fixture %q: %v", line, err)
		}
		count++
		if fx.Kind == "ipc_acl" {
			got := roleAllowsMessage(domain.PrincipalRole(fx.Role), fx.Msg)
			if got != fx.ExpectAllow {
				t.Fatalf("golden fixture mismatch role=%q msg=%q: got allow=%v want=%v", fx.Role, fx.Msg, got, fx.ExpectAllow)
			}
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("scan fixtures: %v", err)
	}
	if count < 20 {
		t.Fatalf("expected >= 20 golden protocol fixtures, got %d", count)
	}
}
