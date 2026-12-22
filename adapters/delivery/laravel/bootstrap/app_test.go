package bootstrap

import (
	"os"
	"path/filepath"
	"testing"

	laravel "go.laravel.com"
)

// The daemon may be started inside somebody's project; neither its .env nor the process
// environment may configure Reel.
func TestForeignEnvIsIgnored(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// go.mod is how the framework finds the directory it takes for the application's.
	write("go.mod", "module foreign\n")
	write(".env", "APP_NAME=Foreign\nAPP_DEBUG=true\nAPP_ENV=local\nSESSION_DRIVER=file\nBROADCAST_CONNECTION=log\n")
	t.Chdir(dir)
	t.Setenv("APP_DEBUG", "true")
	t.Setenv("APP_NAME", "Foreign")
	t.Setenv("APP_KEY", "base64:MDEyMzQ1Njc4OTAxMjM0NTY3ODkwMTIzNDU2Nzg5MDE=")
	t.Setenv("REVERB_APP_SECRET", "foreign")

	app, err := laravel.New(Options(Settings{Origin: "http://reel.localhost:4747", ReverbPort: 40001}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Close() })
	cfg := app.Config()
	if cfg.App.Name != "Reel" || cfg.App.Debug || cfg.App.Env != "production" {
		t.Errorf("app %q, env %q, debug %v", cfg.App.Name, cfg.App.Env, cfg.App.Debug)
	}
	if cfg.Session.Driver != "cookie" || cfg.Broadcasting.Connection != "reverb" {
		t.Errorf("session %q, broadcasting %q", cfg.Session.Driver, cfg.Broadcasting.Connection)
	}
	if key := os.Getenv("APP_KEY"); cfg.App.Key == key || cfg.App.Key == "" {
		t.Error("the key is not Reel's own")
	}
	if apps := cfg.Reverb.Apps; len(apps) != 1 || apps[0].Secret == "foreign" || apps[0].Secret == "" {
		t.Error("the Reverb secret is not Reel's own")
	}
}
