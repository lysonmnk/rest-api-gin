package config

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadSecret_ReleaseEnforcement(t *testing.T) {
	t.Setenv("GIN_MODE", "release")

	// Missing secret must fail in release
	t.Setenv("JWT_SECRET", "")
	if _, err := LoadSecret("JWT_SECRET"); err == nil {
		t.Fatalf("expected error when JWT_SECRET is empty in release mode")
	}

	t.Setenv("SESSION_SECRET", "")
	if _, err := LoadSecret("SESSION_SECRET"); err == nil {
		t.Fatalf("expected error when SESSION_SECRET is empty in release mode")
	}

	// Weak/short secret must fail in release
	t.Setenv("JWT_SECRET", "short-secret")
	if _, err := LoadSecret("JWT_SECRET"); err == nil {
		t.Fatalf("expected error for <32 byte JWT_SECRET in release mode")
	}

	// Known fallback / placeholder secrets must fail even if >= 32 bytes
	insecures := []string{
		"dev-change-this-jwt-secret-in-production-32chars",
		"dev-change-this-session-secret-in-production",
		"super-secret-jwt-key-pabwe-gin-books-2026",
		"ganti-dengan-random-secret-minimal-32-karakter",
	}
	for _, weak := range insecures {
		t.Setenv("JWT_SECRET", weak)
		if _, err := LoadSecret("JWT_SECRET"); err == nil {
			t.Fatalf("expected insecure fallback secret %q to be rejected in release mode", weak)
		}
	}

	// Strong >= 32 byte random secret must succeed
	t.Setenv("JWT_SECRET", "9f3b8c2a1d4e6f708192a3b4c5d6e7f8091a2b3c4d5e6f70")
	sec, err := LoadSecret("JWT_SECRET")
	if err != nil || len(sec) < 32 {
		t.Fatalf("expected valid strong secret in release mode, got len=%d err=%v", len(sec), err)
	}
}

func TestLoadSecret_DevFallbackRandom(t *testing.T) {
	t.Setenv("GIN_MODE", "debug")
	t.Setenv("JWT_SECRET", "")
	sec1, err := LoadSecret("JWT_SECRET")
	if err != nil || len(sec1) != 32 {
		t.Fatalf("expected 32-byte random dev secret, got len=%d err=%v", len(sec1), err)
	}
	sec2, err := LoadSecret("JWT_SECRET")
	if err != nil || string(sec1) == string(sec2) {
		t.Fatalf("expected fresh random dev secret per invocation")
	}
}

func TestLoadDBConfig_ReleaseRequiresPassword(t *testing.T) {
	t.Setenv("GIN_MODE", "release")
	t.Setenv("DB_PASSWORD", "")
	if _, err := LoadDBConfig(); err == nil {
		t.Fatalf("expected error when DB_PASSWORD is empty in release mode")
	}

	t.Setenv("DB_PASSWORD", "ganti-dengan-password-database-kuat")
	if _, err := LoadDBConfig(); err == nil {
		t.Fatalf("expected error when DB_PASSWORD uses placeholder in release mode")
	}

	t.Setenv("DB_PASSWORD", "strong_prod_pg_pass_991")
	cfg, err := LoadDBConfig()
	if err != nil || cfg.Password != "strong_prod_pg_pass_991" {
		t.Fatalf("expected valid DBConfig in release mode, got err=%v", err)
	}

	// Development keeps local fallback cleanly
	t.Setenv("GIN_MODE", "debug")
	t.Setenv("DB_PASSWORD", "")
	devCfg, err := LoadDBConfig()
	if err != nil || devCfg.Password != "postgres" {
		t.Fatalf("expected dev fallback DB password, got %q err=%v", devCfg.Password, err)
	}
}

func TestResolveCookieSecure_ReleaseVsDev(t *testing.T) {
	t.Setenv("GIN_MODE", "release")
	t.Setenv("COOKIE_SECURE", "")
	if sec, err := ResolveCookieSecure(); err != nil || !sec {
		t.Fatalf("expected COOKIE_SECURE to default true in release mode, got sec=%v err=%v", sec, err)
	}

	t.Setenv("COOKIE_SECURE", "false")
	if _, err := ResolveCookieSecure(); err == nil {
		t.Fatalf("expected COOKIE_SECURE=false to be rejected in release mode")
	}

	t.Setenv("COOKIE_SECURE", "true")
	if sec, err := ResolveCookieSecure(); err != nil || !sec {
		t.Fatalf("expected COOKIE_SECURE=true in release mode, got sec=%v err=%v", sec, err)
	}

	t.Setenv("GIN_MODE", "debug")
	t.Setenv("COOKIE_SECURE", "")
	if sec, err := ResolveCookieSecure(); err != nil || sec {
		t.Fatalf("expected COOKIE_SECURE default false in dev mode, got sec=%v err=%v", sec, err)
	}
}

func TestValidateStartupConfig_SubprocessFailsInRelease(t *testing.T) {
	if os.Getenv("GO_WANT_HELPER_PROCESS") == "1" {
		if err := ValidateStartupConfig(); err != nil {
			os.Stderr.WriteString(err.Error())
			os.Exit(2)
		}
		os.Exit(0)
	}

	cases := []struct {
		name string
		env  []string
		want string
	}{
		{
			name: "missing JWT_SECRET",
			env: []string{
				"GIN_MODE=release",
				"JWT_SECRET=",
				"SESSION_SECRET=strong-session-secret-at-least-32-chars",
				"DB_PASSWORD=strong-db-pass",
				"COOKIE_SECURE=true",
				"ALLOWED_ORIGINS=https://books.example",
			},
			want: "JWT_SECRET",
		},
		{
			name: "missing SESSION_SECRET",
			env: []string{
				"GIN_MODE=release",
				"JWT_SECRET=strong-jwt-secret-at-least-32-characters",
				"SESSION_SECRET=",
				"DB_PASSWORD=strong-db-pass",
				"COOKIE_SECURE=true",
				"ALLOWED_ORIGINS=https://books.example",
			},
			want: "SESSION_SECRET",
		},
		{
			name: "missing DB_PASSWORD",
			env: []string{
				"GIN_MODE=release",
				"JWT_SECRET=strong-jwt-secret-at-least-32-characters",
				"SESSION_SECRET=strong-session-secret-at-least-32-chars",
				"DB_PASSWORD=",
				"COOKIE_SECURE=true",
				"ALLOWED_ORIGINS=https://books.example",
			},
			want: "DB_PASSWORD",
		},
		{
			name: "insecure COOKIE_SECURE=false",
			env: []string{
				"GIN_MODE=release",
				"JWT_SECRET=strong-jwt-secret-at-least-32-characters",
				"SESSION_SECRET=strong-session-secret-at-least-32-chars",
				"DB_PASSWORD=strong-db-pass",
				"COOKIE_SECURE=false",
				"ALLOWED_ORIGINS=https://books.example",
			},
			want: "COOKIE_SECURE",
		},
		{
			name: "missing ALLOWED_ORIGINS",
			env: []string{
				"GIN_MODE=release",
				"JWT_SECRET=strong-jwt-secret-at-least-32-characters",
				"SESSION_SECRET=strong-session-secret-at-least-32-chars",
				"DB_PASSWORD=strong-db-pass",
				"COOKIE_SECURE=true",
				"ALLOWED_ORIGINS=",
			},
			want: "ALLOWED_ORIGINS",
		},
		{
			name: "wildcard ALLOWED_ORIGINS",
			env: []string{
				"GIN_MODE=release",
				"JWT_SECRET=strong-jwt-secret-at-least-32-characters",
				"SESSION_SECRET=strong-session-secret-at-least-32-chars",
				"DB_PASSWORD=strong-db-pass",
				"COOKIE_SECURE=true",
				"ALLOWED_ORIGINS=*",
			},
			want: "ALLOWED_ORIGINS",
		},
		{
			name: "invalid ALLOWED_ORIGINS path",
			env: []string{
				"GIN_MODE=release",
				"JWT_SECRET=strong-jwt-secret-at-least-32-characters",
				"SESSION_SECRET=strong-session-secret-at-least-32-chars",
				"DB_PASSWORD=strong-db-pass",
				"COOKIE_SECURE=true",
				"ALLOWED_ORIGINS=https://books.example/path",
			},
			want: "ALLOWED_ORIGINS",
		},
		{
			name: "invalid TRUSTED_PROXIES CIDR",
			env: []string{
				"GIN_MODE=release",
				"JWT_SECRET=strong-jwt-secret-at-least-32-characters",
				"SESSION_SECRET=strong-session-secret-at-least-32-chars",
				"DB_PASSWORD=strong-db-pass",
				"COOKIE_SECURE=true",
				"ALLOWED_ORIGINS=https://books.example",
				"TRUSTED_PROXIES=10.0.0.1/99",
			},
			want: "TRUSTED_PROXIES",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cmd := exec.Command(os.Args[0], "-test.run=TestValidateStartupConfig_SubprocessFailsInRelease")
			cmd.Env = append(os.Environ(), append(tc.env, "GO_WANT_HELPER_PROCESS=1")...)
			out, err := cmd.CombinedOutput()
			if err == nil {
				t.Fatalf("expected non-zero startup exit for %s, got success", tc.name)
			}
			if !strings.Contains(string(out), tc.want) {
				t.Fatalf("expected error output mentioning %s, got: %s", tc.want, string(out))
			}
		})
	}
}

func TestRepoHygiene_GitIgnoreDockerComposeAndEnvExample(t *testing.T) {
	rootDir := filepath.Clean("..")

	// 1. Pastikan .env diabaikan Git dan tidak ter-track, sedangkan .env.example tidak diabaikan (.gitignore mengizinkannya) dan tersedia.
	if cmd := exec.Command("git", "-C", rootDir, "check-ignore", "-q", ".env"); cmd.Run() != nil {
		t.Fatalf(".env belum diabaikan oleh .gitignore")
	}
	if cmd := exec.Command("git", "-C", rootDir, "check-ignore", "-q", ".env.production"); cmd.Run() != nil {
		t.Fatalf(".env.* belum diabaikan oleh .gitignore")
	}
	if out, err := exec.Command("git", "-C", rootDir, "ls-files", ".env").CombinedOutput(); err != nil || strings.TrimSpace(string(out)) != "" {
		t.Fatalf(".env tidak boleh masuk git ls-files, got %q (err=%v)", string(out), err)
	}
	if cmd := exec.Command("git", "-C", rootDir, "check-ignore", "-q", ".env.example"); cmd.Run() == nil {
		t.Fatalf(".env.example tidak boleh diabaikan oleh .gitignore")
	}
	envExampleBytes, err := os.ReadFile(filepath.Join(rootDir, ".env.example"))
	if err != nil {
		t.Fatalf(".env.example tidak ditemukan: %v", err)
	}
	envExample := string(envExampleBytes)
	if strings.Contains(envExample, "DB_PASSWORD=postgres") {
		t.Fatalf(".env.example tidak boleh berisi password database default 'postgres'")
	}
	if !strings.Contains(envExample, "COOKIE_SECURE=true") {
		t.Fatalf(".env.example wajib mencontohkan COOKIE_SECURE=true")
	}

	// 2. Pastikan docker-compose.yml tidak memiliki fallback secret/password insecure dan COOKIE_SECURE default true.
	composeBytes, err := os.ReadFile(filepath.Join(rootDir, "docker-compose.yml"))
	if err != nil {
		t.Fatalf("gagal membaca docker-compose.yml: %v", err)
	}
	compose := string(composeBytes)
	forbidden := []string{
		"DB_PASSWORD:-postgres",
		"POSTGRES_PASSWORD:-postgres",
		":-dev-change-this",
		"COOKIE_SECURE: ${COOKIE_SECURE:-false}",
	}
	for _, bad := range forbidden {
		if strings.Contains(compose, bad) {
			t.Fatalf("docker-compose.yml masih mengandung fallback tidak aman: %q", bad)
		}
	}
	required := []string{
		"${DB_PASSWORD:?",
		"${JWT_SECRET:?",
		"${SESSION_SECRET:?",
		"${ALLOWED_ORIGINS:?",
		"${APP_DOMAIN:?",
		"${ACME_EMAIL:?",
		"COOKIE_SECURE: ${COOKIE_SECURE:-true}",
		"internal: true",
		"172.30.0.10/32",
		"- \"80:80\"",
		"- \"443:443\"",
		"caddy:2-alpine",
	}
	for _, req := range required {
		if !strings.Contains(compose, req) {
			t.Fatalf("docker-compose.yml tidak mewajibkan variabel/konfigurasi aman: %q", req)
		}
	}
	for _, disallowed := range []string{
		"\"5432:5432\"",
		"\"${PORT:-8080}:8080\"",
		"ALLOWED_ORIGINS: ${ALLOWED_ORIGINS:-http://localhost:8080}",
	} {
		if strings.Contains(compose, disallowed) {
			t.Fatalf("docker-compose.yml production tidak boleh mengandung konfigurasi rentan %q", disallowed)
		}
	}

	// 3. Pastikan .dockerignore melindungi file .env* sambil tetap mengizinkan .env.example dan deploy/caddy/Caddyfile tersedia.
	dockerIgnoreBytes, err := os.ReadFile(filepath.Join(rootDir, ".dockerignore"))
	if err != nil {
		t.Fatalf("gagal membaca .dockerignore: %v", err)
	}
	dockerIgnore := string(dockerIgnoreBytes)
	for _, wantIgnore := range []string{".env", ".env.*", "!.env.example"} {
		if !strings.Contains(dockerIgnore, wantIgnore) {
			t.Fatalf(".dockerignore wajib memuat %q", wantIgnore)
		}
	}
	caddyBytes, err := os.ReadFile(filepath.Join(rootDir, "deploy", "caddy", "Caddyfile"))
	if err != nil {
		t.Fatalf("deploy/caddy/Caddyfile tidak ditemukan: %v", err)
	}
	caddyfile := string(caddyBytes)
	if !strings.Contains(caddyfile, "reverse_proxy app:8080") || !strings.Contains(caddyfile, "{$APP_DOMAIN}") {
		t.Fatalf("deploy/caddy/Caddyfile tidak memuat konfigurasi proxy HTTPS yang diharapkan")
	}

	// 4. Pastikan konfigurasi rilis production (REL-01 & REL-07) mewajibkan APP_IMAGE eksplisit,
	// tidak melakukan build lokal diam-diam, menetapkan project name literal & GIN_MODE=release, dan terpisah dari dev.
	extractTopLevelComposeName := func(content string) (string, bool) {
		for _, rawLine := range strings.Split(content, "\n") {
			line := strings.TrimRight(rawLine, "\r")
			if strings.HasPrefix(line, "name:") {
				return strings.TrimSpace(strings.TrimPrefix(line, "name:")), true
			}
		}
		return "", false
	}

	prodProjectName, ok := extractTopLevelComposeName(compose)
	if !ok || prodProjectName != "gin-books" || strings.Contains(prodProjectName, "${") {
		t.Fatalf("docker-compose.yml production wajib memakai top-level literal name: gin-books, got %q (found=%v)", prodProjectName, ok)
	}
	for _, wantRelease := range []string{
		"image: ${APP_IMAGE:?",
		"GIN_MODE: release",
	} {
		if !strings.Contains(compose, wantRelease) {
			t.Fatalf("docker-compose.yml production wajib memuat konfigurasi rilis %q", wantRelease)
		}
	}
	for _, disallowedRelease := range []string{
		"build: .",
		":latest",
		"APP_IMAGE:-",
		"GIN_MODE: debug",
	} {
		if strings.Contains(compose, disallowedRelease) {
			t.Fatalf("docker-compose.yml production tidak boleh mengandung konfigurasi mutable/dev %q", disallowedRelease)
		}
	}
	hasActiveAppImage := false
	for _, rawLine := range strings.Split(envExample, "\n") {
		trimmed := strings.TrimSpace(rawLine)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if strings.HasPrefix(trimmed, "COMPOSE_PROJECT_NAME=") {
			t.Fatalf(".env.example tidak boleh mendefinisikan COMPOSE_PROJECT_NAME secara aktif (%q) karena menimpa isolasi docker-compose.dev.yml", trimmed)
		}
		if strings.HasPrefix(trimmed, "APP_IMAGE=gin-books-api:") {
			hasActiveAppImage = true
		}
	}
	if !hasActiveAppImage {
		t.Fatalf(".env.example wajib mendokumentasikan APP_IMAGE=gin-books-api:<tag-versi-commit>")
	}
	if strings.Contains(envExample, "APP_IMAGE=gin-books-api:latest") || strings.Contains(envExample, "APP_IMAGE=gin-books-api:dev") {
		t.Fatalf(".env.example tidak boleh memakai tag mutable :latest atau :dev pada APP_IMAGE")
	}

	devComposeBytes, err := os.ReadFile(filepath.Join(rootDir, "docker-compose.dev.yml"))
	if err != nil {
		t.Fatalf("gagal membaca docker-compose.dev.yml: %v", err)
	}
	devCompose := string(devComposeBytes)
	devProjectName, ok := extractTopLevelComposeName(devCompose)
	if !ok || devProjectName != "gin-books-dev" || strings.Contains(devProjectName, "${") {
		t.Fatalf("docker-compose.dev.yml wajib memakai top-level literal name: gin-books-dev, got %q (found=%v)", devProjectName, ok)
	}
	if devProjectName == prodProjectName {
		t.Fatalf("project name default development dan production tidak boleh sama: %q", devProjectName)
	}
	for _, wantDev := range []string{
		"image: gin-books-api:dev",
		"build: .",
		"pgdata_dev",
		"pdf_uploads_dev",
	} {
		if !strings.Contains(devCompose, wantDev) {
			t.Fatalf("docker-compose.dev.yml wajib memuat pemisahan development %q", wantDev)
		}
	}

	dockerfileBytes, err := os.ReadFile(filepath.Join(rootDir, "Dockerfile"))
	if err != nil {
		t.Fatalf("gagal membaca Dockerfile: %v", err)
	}
	dockerfile := string(dockerfileBytes)
	for _, wantDocker := range []string{
		"ARG VERSION=dev",
		"ARG GIT_COMMIT=unknown",
		"ARG BUILD_TIME=unknown",
		"org.opencontainers.image.version=\"${VERSION}\"",
		"org.opencontainers.image.revision=\"${GIT_COMMIT}\"",
		"org.opencontainers.image.created=\"${BUILD_TIME}\"",
		"USER app",
	} {
		if !strings.Contains(dockerfile, wantDocker) {
			t.Fatalf("Dockerfile wajib memuat %q untuk traceability rilis & keamanan non-root", wantDocker)
		}
	}
}

func TestLoadAllowedOrigins_DevAndReleaseValidation(t *testing.T) {
	t.Setenv("GIN_MODE", "debug")
	t.Setenv("ALLOWED_ORIGINS", "")
	origins, err := LoadAllowedOrigins()
	if err != nil || len(origins) != 0 {
		t.Fatalf("dev empty ALLOWED_ORIGINS = (%v, %v), want nil slice and nil err", origins, err)
	}

	t.Setenv("GIN_MODE", "release")
	t.Setenv("ALLOWED_ORIGINS", "")
	if _, err := LoadAllowedOrigins(); err == nil {
		t.Fatalf("release empty ALLOWED_ORIGINS harus ditolak")
	}

	for _, bad := range []string{
		"*",
		"https://app.example, *",
		"ftp://app.example",
		"https://app.example/path",
		"https://app.example?a=1",
		"https://app.example#frag",
		"https://user@app.example",
		"http://:3000",
		"http://localhost:99999",
		",",
	} {
		t.Setenv("ALLOWED_ORIGINS", bad)
		if _, err := LoadAllowedOrigins(); err == nil {
			t.Fatalf("ALLOWED_ORIGINS=%q seharusnya ditolak", bad)
		}
	}

	t.Setenv("ALLOWED_ORIGINS", "  https://App.Example:8443 , http://localhost:3000 , https://app.example:8443 ")
	normalized, err := LoadAllowedOrigins()
	if err != nil {
		t.Fatalf("valid ALLOWED_ORIGINS gagal: %v", err)
	}
	if len(normalized) != 2 || normalized[0] != "https://app.example:8443" || normalized[1] != "http://localhost:3000" {
		t.Fatalf("normalized origins = %v, want [https://app.example:8443 http://localhost:3000]", normalized)
	}
}

func TestLoadTrustedProxies_Validation(t *testing.T) {
	t.Setenv("TRUSTED_PROXIES", "")
	if proxies, err := LoadTrustedProxies(); err != nil || len(proxies) != 0 {
		t.Fatalf("empty TRUSTED_PROXIES = (%v, %v), want (nil, nil)", proxies, err)
	}

	t.Setenv("TRUSTED_PROXIES", " 127.0.0.1 , 10.0.0.0/8 , 127.0.0.1 ")
	proxies, err := LoadTrustedProxies()
	if err != nil || len(proxies) != 2 || proxies[0] != "127.0.0.1" || proxies[1] != "10.0.0.0/8" {
		t.Fatalf("valid TRUSTED_PROXIES = (%v, %v)", proxies, err)
	}

	for _, bad := range []string{"not-an-ip", "10.0.0.1/33", "192.168.1.1, bad-ip", ","} {
		t.Setenv("TRUSTED_PROXIES", bad)
		if _, err := LoadTrustedProxies(); err == nil {
			t.Fatalf("invalid TRUSTED_PROXIES=%q seharusnya ditolak", bad)
		}
	}
}
