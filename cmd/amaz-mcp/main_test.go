package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// TestStdioListTools builds the binary and lists its tools over stdio. It
// never logs in: listing tools needs no Zepp call.
func TestStdioListTools(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "amaz-mcp")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	cmd := exec.Command(bin)
	cmd.Env = append(os.Environ(), "ZEPP_EMAIL=test@example.com", "ZEPP_PASSWORD=x",
		"ZEPP_TOKEN_CACHE="+t.TempDir(), "ZEPP_TIMEZONE=America/Sao_Paulo")

	ctx := context.Background()
	client := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil)
	session, err := client.Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	res, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"amaz_auth_status": false, "amaz_period_summary": false, "amaz_daily_summary": false,
		"amaz_sleep": false, "amaz_heart_rate": false, "amaz_list_workouts": false, "amaz_workout_detail": false,
		"amaz_health_metrics": false, "amaz_profile": false}
	for _, tool := range res.Tools {
		want[tool.Name] = true
	}
	for name, seen := range want {
		if !seen {
			t.Errorf("tool %s not listed", name)
		}
	}
}
