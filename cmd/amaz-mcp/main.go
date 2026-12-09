// Command amaz-mcp is a local, read-only MCP server (stdio) for Amazfit/Zepp
// health and workout data.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"
	_ "time/tzdata" // IANA zones even on minimal systems

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/protonspy/amaz-mcp/internal/exdb"
	"github.com/protonspy/amaz-mcp/internal/fit"
	"github.com/protonspy/amaz-mcp/internal/tools"
	"github.com/protonspy/amaz-mcp/internal/zepp"
)

var version = "0.2.0"

// loadEnvFile reads KEY=VALUE lines; real environment variables win. Values
// are never logged: this file holds a password.
func loadEnvFile(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") || !strings.Contains(line, "=") {
			continue
		}
		k, v, _ := strings.Cut(line, "=")
		k = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(k), "export "))
		v = strings.TrimSpace(v)
		if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
			v = v[1 : len(v)-1]
		}
		if _, set := os.LookupEnv(k); k != "" && !set {
			os.Setenv(k, v)
		}
	}
	return sc.Err()
}

func main() {
	log.SetOutput(os.Stderr) // stdout belongs to the MCP protocol
	log.SetFlags(0)
	envFile := flag.String("env-file", os.Getenv("AMAZ_ENV_FILE"), "KEY=VALUE file with ZEPP_EMAIL, ZEPP_PASSWORD, ZEPP_TIMEZONE...")
	showVersion := flag.Bool("version", false, "print version and exit")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "usage: amaz-mcp [--env-file FILE]          run the MCP server on stdio\n"+
			"       amaz-mcp [--env-file FILE] check    log in once and print the auth status\n"+
			"       amaz-mcp [--env-file FILE] fit-backup DIR [KEEP]   copy the diary to DIR, keep the newest KEEP (default 14)\n")
		flag.PrintDefaults()
	}
	flag.Parse()
	if *showVersion {
		fmt.Println(version)
		return
	}
	if *envFile != "" {
		if err := loadEnvFile(*envFile); err != nil {
			log.Fatalf("amaz-mcp: env file: %v", err)
		}
	}
	client, err := zepp.NewClientFromEnv()
	if err != nil {
		log.Fatalf("amaz-mcp: %v", err)
	}

	if flag.Arg(0) == "check" {
		cred, err := client.Credential()
		if err != nil {
			log.Fatalf("login failed: %v", err)
		}
		b, _ := json.MarshalIndent(map[string]any{
			"logged_in": true, "region_host": cred.RegionHost, "country_code": cred.CountryCode,
			"token_expires_at": cred.ExpiryTime(), "timezone": client.Location.String(),
		}, "", "  ")
		fmt.Println(string(b))
		return
	}

	store := openFit(client.Location)
	if flag.Arg(0) == "fit-backup" {
		if store == nil {
			log.Fatal("fit-backup: the diary is disabled (AMAZ_FIT_DB=off) or could not be opened")
		}
		if err := backup(store, flag.Arg(1), flag.Arg(2)); err != nil {
			log.Fatalf("fit-backup: %v", err)
		}
		return
	}

	server := mcp.NewServer(&mcp.Implementation{Name: "amaz-mcp", Version: version}, &mcp.ServerOptions{
		Instructions: "amaz_* tools: read-only Amazfit watch data via the Zepp cloud. fit_* tools: the user's local training, " +
			"nutrition, supplement and body diary (writes only to a local file). lib_* tools: offline exercise library with " +
			"reference images. Dates are local (YYYY-MM-DD). 'no_data' means Zepp returned nothing, which is not proof the " +
			"user did nothing. Not medical advice.",
	})
	tools.Register(server, client)
	if store != nil {
		var lib *exdb.DB
		if cache := exerciseCacheDir(); cache != "" {
			if lib, err = exdb.Load(cache); err != nil {
				log.Printf("amaz-mcp: exercise library disabled: %v", err)
				lib = nil
			}
		}
		tools.RegisterFit(server, store, client, lib)
	}
	if err := server.Run(context.Background(), &mcp.StdioTransport{}); err != nil {
		log.Fatalf("amaz-mcp: %v", err)
	}
}

func dataDir() string {
	if d := os.Getenv("ZEPP_TOKEN_CACHE"); d != "" && d != "off" {
		return expandHome(d)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".amaz-mcp")
}

// openFit opens the diary (AMAZ_FIT_DB, default ~/.amaz-mcp/fit.db; "off" disables).
func openFit(loc *time.Location) *fit.Store {
	path := expandHome(os.Getenv("AMAZ_FIT_DB"))
	if path == "off" {
		return nil
	}
	if path == "" {
		d := dataDir()
		if d == "" {
			log.Printf("amaz-mcp: diary disabled: no home directory")
			return nil
		}
		path = filepath.Join(d, "fit.db")
	}
	s, err := fit.Open(path, loc)
	if err != nil {
		log.Printf("amaz-mcp: diary disabled: %v", err)
		return nil
	}
	return s
}

// exerciseCacheDir holds downloaded reference images (AMAZ_EXERCISE_CACHE, "off" disables the library).
func exerciseCacheDir() string {
	d := expandHome(os.Getenv("AMAZ_EXERCISE_CACHE"))
	if d == "off" {
		return ""
	}
	if d == "" {
		if base := dataDir(); base != "" {
			d = filepath.Join(base, "exercises")
		}
	}
	return d
}

func backup(s *fit.Store, dir, keepArg string) error {
	if dir == "" {
		return fmt.Errorf("usage: amaz-mcp fit-backup DIR [KEEP]")
	}
	keep := 14
	if keepArg != "" {
		if _, err := fmt.Sscanf(keepArg, "%d", &keep); err != nil || keep < 1 {
			return fmt.Errorf("KEEP must be a positive number")
		}
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	dest := filepath.Join(dir, "fit-"+time.Now().Format("20060102-150405")+".db")
	if err := s.Backup(dest); err != nil {
		return err
	}
	fmt.Println(dest)
	old, _ := filepath.Glob(filepath.Join(dir, "fit-*.db"))
	for i := 0; i < len(old)-keep; i++ { // names sort by time
		os.Remove(old[i])
	}
	return nil
}

func expandHome(p string) string {
	if strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, p[2:])
		}
	}
	return p
}
