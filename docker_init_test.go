package main

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestDockerInitResolvesMtgMultiWithoutGitHubAPI(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("DockerInit.sh requires POSIX sh")
	}
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("sh is unavailable")
	}
	for _, tool := range []string{"unzip", "tar"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is unavailable", tool)
		}
	}
	scriptPath, err := filepath.Abs("DockerInit.sh")
	if err != nil {
		t.Fatal(err)
	}

	fixturesDir := t.TempDir()
	writeMockZip(t, filepath.Join(fixturesDir, "Xray-linux-64.zip"), map[string]string{
		"xray":        "#!/bin/sh\nexit 0\n",
		"geoip.dat":   "xray-geoip",
		"geosite.dat": "xray-geosite",
	})
	writeMockZip(t, filepath.Join(fixturesDir, "Xray-linux-arm32-v7a.zip"), map[string]string{
		"xray":        "#!/bin/sh\nexit 0\n",
		"geoip.dat":   "xray-geoip",
		"geosite.dat": "xray-geosite",
	})
	writeMockTarGz(t, filepath.Join(fixturesDir, "mtg-multi-1.16.0-linux-amd64.tar.gz"), map[string]string{
		"mtg-multi-1.16.0-linux-amd64/mtg-multi": "#!/bin/sh\nexit 0\n",
	})
	writeMockTarGz(t, filepath.Join(fixturesDir, "mtg-multi-1.16.0-linux-armv7.tar.gz"), map[string]string{
		"mtg-multi-1.16.0-linux-armv7/mtg-multi": "#!/bin/sh\nexit 0\n",
	})
	for _, dat := range []string{"geoip.dat", "geosite.dat"} {
		if err := os.WriteFile(filepath.Join(fixturesDir, dat), []byte("rules-"+dat), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	mockBin := t.TempDir()
	mockCurl := `#!/bin/sh
printf '<%s>' "$@" >> "$XUI_TEST_CURL_LOG"
printf '\n' >> "$XUI_TEST_CURL_LOG"
url=""
for arg in "$@"; do
  case "$arg" in
    http://*|https://*) url="$arg" ;;
  esac
done
case "$url" in
  *api.github.com*)
    exit 22
    ;;
  "https://github.com/agassiz/mtg-multi/releases/latest")
    printf '%s' "$XUI_TEST_MTG_REDIRECT"
    exit 0
    ;;
esac
base=$(basename "$url")
if [ -f "$XUI_TEST_FIXTURES/$base" ]; then
  cp "$XUI_TEST_FIXTURES/$base" "./$base"
  exit 0
fi
exit 22
`
	if err := os.WriteFile(filepath.Join(mockBin, "curl"), []byte(mockCurl), 0o755); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name        string
		arch        string
		variant     string
		redirectURL string
		wantOK      bool
		wantXray    string
		wantMtg     string
		wantMtgURL  string
	}{
		{
			name:        "amd64",
			arch:        "amd64",
			variant:     "",
			redirectURL: "https://github.com/agassiz/mtg-multi/releases/tag/v1.16.0",
			wantOK:      true,
			wantXray:    "xray-linux-amd64",
			wantMtg:     "mtg-linux-amd64",
			wantMtgURL:  "https://github.com/agassiz/mtg-multi/releases/download/v1.16.0/mtg-multi-1.16.0-linux-amd64.tar.gz",
		},
		{
			name:        "arm_v7",
			arch:        "arm",
			variant:     "v7",
			redirectURL: "https://github.com/agassiz/mtg-multi/releases/tag/v1.16.0",
			wantOK:      true,
			wantXray:    "xray-linux-arm32",
			wantMtg:     "mtg-linux-arm",
			wantMtgURL:  "https://github.com/agassiz/mtg-multi/releases/download/v1.16.0/mtg-multi-1.16.0-linux-armv7.tar.gz",
		},
		{
			name:        "empty_redirect_fails",
			arch:        "amd64",
			variant:     "",
			redirectURL: "",
			wantOK:      false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			workDir := t.TempDir()
			logPath := filepath.Join(t.TempDir(), "curl.log")
			cmd := exec.Command(sh, scriptPath, tc.arch, tc.variant)
			cmd.Dir = workDir
			cmd.Env = append(os.Environ(),
				"PATH="+mockBin+string(os.PathListSeparator)+os.Getenv("PATH"),
				"XUI_TEST_CURL_LOG="+logPath,
				"XUI_TEST_FIXTURES="+fixturesDir,
				"XUI_TEST_MTG_REDIRECT="+tc.redirectURL,
			)
			output, err := cmd.CombinedOutput()
			if (err == nil) != tc.wantOK {
				t.Fatalf("exit err=%v, wantOK=%v; output:\n%s", err, tc.wantOK, output)
			}
			logBytes, err := os.ReadFile(logPath)
			if err != nil {
				t.Fatal(err)
			}
			curlLog := string(logBytes)
			if strings.Contains(curlLog, "api.github.com") {
				t.Fatalf("DockerInit.sh still called api.github.com:\n%s", curlLog)
			}
			if !tc.wantOK {
				if !strings.Contains(string(output), "DockerInit: could not resolve the latest mtg-multi release tag") {
					t.Fatalf("unexpected error output:\n%s", output)
				}
				return
			}
			if !strings.Contains(curlLog, "<--retry>") {
				t.Fatalf("expected curl calls to include --retry:\n%s", curlLog)
			}
			var sawRedirectCheck, sawMtgDownload bool
			for _, line := range strings.Split(strings.TrimSpace(curlLog), "\n") {
				if strings.Contains(line, "<https://github.com/agassiz/mtg-multi/releases/latest>") {
					sawRedirectCheck = true
					// -L follows the 302 and leaves %{redirect_url} empty.
					if strings.Contains(line, "<-L>") || strings.Contains(line, "<-sfL>") || strings.Contains(line, "<-sfLRO>") {
						t.Fatalf("redirect lookup must not follow redirects with -L: %s", line)
					}
				}
				if strings.Contains(line, "<"+tc.wantMtgURL+">") {
					sawMtgDownload = true
				}
			}
			if !sawRedirectCheck {
				t.Fatalf("missing redirect lookup for agassiz/mtg-multi:\n%s", curlLog)
			}
			if !sawMtgDownload {
				t.Fatalf("missing download URL %q:\n%s", tc.wantMtgURL, curlLog)
			}
			for _, name := range []string{tc.wantXray, tc.wantMtg, "geoip.dat", "geosite.dat"} {
				path := filepath.Join(workDir, "build", "bin", name)
				info, err := os.Stat(path)
				if err != nil {
					t.Fatalf("missing output %s: %v", name, err)
				}
				if name == tc.wantMtg && info.Mode()&0o111 == 0 {
					t.Fatalf("%s is not executable: mode=%v", name, info.Mode())
				}
			}
		})
	}
}

func writeMockZip(t *testing.T, path string, files map[string]string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
}

func writeMockTarGz(t *testing.T, path string, files map[string]string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gw := gzip.NewWriter(f)
	tw := tar.NewWriter(gw)
	for name, content := range files {
		hdr := &tar.Header{
			Name: name,
			Mode: 0o644,
			Size: int64(len(content)),
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gw.Close(); err != nil {
		t.Fatal(err)
	}
}
