package plugin

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/fcgi"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gopkg.in/ini.v1"
)

func TestPublicMetricKeysAreCanonical(t *testing.T) {
	want := []string{
		"phpfpm.pool.list",
		"phpfpm.pool.discovery",
		"phpfpm.pool.status",
		"phpfpm.pool.status.full",
		"phpfpm.pool.ping",
		"phpfpm.pool.resources",
	}
	if len(metrics) != len(want) {
		t.Fatalf("registered metric count = %d, want %d", len(metrics), len(want))
	}
	for _, key := range want {
		if _, ok := metrics[key]; !ok {
			t.Errorf("canonical metric %q is not registered", key)
		}
	}
	for _, legacy := range []string{
		"phpfpm.pools",
		"phpfpm.pool_status",
		"phpfpm.pool_status_full",
		"phpfpm.pool_ping",
	} {
		if _, ok := metrics[legacy]; ok {
			t.Errorf("legacy metric %q must not be registered", legacy)
		}
	}
}

func TestPoolIDStableAndDistinct(t *testing.T) {
	a := poolID("www", "/run/php/php82-www.sock", "/etc/php/8.2/fpm/pool.d/www.conf")
	b := poolID("www", "/run/php/php82-www.sock", "/etc/php/8.2/fpm/pool.d/www.conf")
	c := poolID("www", "/run/php/php74-www.sock", "/etc/php/7.4/fpm/pool.d/www.conf")

	if a != b {
		t.Fatalf("stable inputs produced different IDs: %q != %q", a, b)
	}
	if a == c {
		t.Fatalf("different pool instances produced the same ID: %q", a)
	}
	if !strings.HasPrefix(a, "v1-") || len(a) != 35 {
		t.Fatalf("unexpected ID format: %q", a)
	}
}

func TestNormalizeListener(t *testing.T) {
	tests := []struct {
		name     string
		listen   string
		prefix   string
		want     string
		wantType listenType
		wantErr  bool
	}{
		{name: "absolute unix", listen: "/run/php/fpm", want: filepath.Clean("/run/php/fpm"), wantType: UnixFastCGI},
		{name: "unix sock suffix", listen: "/run/php/fpm.sock", want: filepath.Clean("/run/php/fpm.sock"), wantType: UnixFastCGI},
		{name: "relative unix with pool prefix", listen: "status.sock", prefix: "/run/php/$pool", want: filepath.Clean("/run/php/www/status.sock"), wantType: UnixFastCGI},
		{name: "port only", listen: "9000", want: "127.0.0.1:9000", wantType: TCPFastCGI},
		{name: "ipv4", listen: "127.0.0.1:9000", want: "127.0.0.1:9000", wantType: TCPFastCGI},
		{name: "wildcard ipv4", listen: "0.0.0.0:9000", want: "127.0.0.1:9000", wantType: TCPFastCGI},
		{name: "hostname", listen: "localhost:9000", want: "localhost:9000", wantType: TCPFastCGI},
		{name: "ipv6", listen: "[::1]:9000", want: "[::1]:9000", wantType: TCPFastCGI},
		{name: "wildcard ipv6", listen: "[::]:9000", want: "[::1]:9000", wantType: TCPFastCGI},
		{name: "bad port", listen: "127.0.0.1:70000", wantErr: true},
		{name: "unbracketed ipv6", listen: "::1:9000", wantErr: true},
		{name: "empty", listen: "", wantErr: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, gotType, err := normalizeListener(test.listen, test.prefix, "www")
			if test.wantErr {
				if err == nil {
					t.Fatalf("expected error, got listener=%q type=%d", got, gotType)
				}
				return
			}
			if err != nil || got != test.want || gotType != test.wantType {
				t.Fatalf("got listener=%q type=%d err=%v, want listener=%q type=%d", got, gotType, err, test.want, test.wantType)
			}
		})
	}
}

func TestExtractPoolConfiguration(t *testing.T) {
	cfg, err := ini.Load([]byte(`[www]
listen = 127.0.0.1:9074
pm = ondemand
pm.status_path = custom-status
ping.path = /health
ping.response = alive
`))
	if err != nil {
		t.Fatal(err)
	}
	pool, err := extractPoolFromConfig("/etc/php-fpm.d/www.conf", "www", cfg.Section("www").Keys())
	if err != nil {
		t.Fatal(err)
	}
	if pool.ListenType != TCPFastCGI || pool.Listen != "127.0.0.1:9074" {
		t.Fatalf("unexpected listener: %+v", pool)
	}
	if pool.StatusPath != "/custom-status" || pool.PingPath != "/health" || pool.PingResponse != "alive" {
		t.Fatalf("unexpected endpoints: %+v", pool)
	}
	if pool.ProcessManager != "ondemand" {
		t.Fatalf("unexpected process manager: %q", pool.ProcessManager)
	}
}

type fakeFastCGI struct {
	response func(map[string]string) (*http.Response, error)
	closed   bool
}

func (f *fakeFastCGI) Get(options map[string]string) (*http.Response, error) {
	return f.response(options)
}

func (f *fakeFastCGI) Close() {
	f.closed = true
}

func TestStatusPingAndTCPFastCGIRouting(t *testing.T) {
	originalDialer := dialFastCGI
	defer func() { dialFastCGI = originalDialer }()

	var networks []string
	var addresses []string
	var clients []*fakeFastCGI
	dialFastCGI = func(network, address string, _ time.Duration) (fastCGIClient, error) {
		networks = append(networks, network)
		addresses = append(addresses, address)
		client := &fakeFastCGI{response: func(options map[string]string) (*http.Response, error) {
			var body string
			switch {
			case options["SCRIPT_NAME"] == "/fpm-status" && options["QUERY_STRING"] == "json":
				body = `{"pool":"www","memory peak":1234}`
			case options["SCRIPT_NAME"] == "/fpm-status" && options["QUERY_STRING"] == "json&full":
				body = `{"pool":"www","processes":[{"pid":42,"future field":"preserved"}]}`
			case options["SCRIPT_NAME"] == "/fpm-ping":
				body = "alive\n"
			default:
				return nil, fmt.Errorf("unexpected FastCGI options: %#v", options)
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Status:     "200 OK",
				Body:       io.NopCloser(strings.NewReader(body)),
			}, nil
		}}
		clients = append(clients, client)
		return client, nil
	}

	pool := Pool{
		Name:         "www",
		Listen:       "127.0.0.1:9074",
		ListenType:   TCPFastCGI,
		ConfigPath:   "/etc/php-fpm.d/www.conf",
		StatusPath:   "/fpm-status",
		PingPath:     "/fpm-ping",
		PingResponse: "alive",
	}
	brief, err := pool.GetStatus(5)
	if err != nil {
		t.Fatalf("brief status failed: %v", err)
	}
	if brief.MemoryPeak == nil || *brief.MemoryPeak != 1234 {
		t.Fatalf("memory peak was not decoded: %+v", brief.MemoryPeak)
	}
	full, err := pool.GetFullStatus(5)
	if err != nil || !strings.Contains(full, `"future field":"preserved"`) {
		t.Fatalf("full status failed or lost fields: result=%s err=%v", full, err)
	}
	ping, err := pool.Ping(5)
	if err != nil || ping != 1 {
		t.Fatalf("ping failed: result=%d err=%v", ping, err)
	}
	for i := range networks {
		if networks[i] != "tcp" || addresses[i] != "127.0.0.1:9074" {
			t.Fatalf("request %d used %s %s", i, networks[i], addresses[i])
		}
		if !clients[i].closed {
			t.Fatalf("request %d did not close its FastCGI connection", i)
		}
	}
}

func TestTCPFastCGIEndToEnd(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	serverDone := make(chan error, 1)
	go func() {
		serverDone <- fcgi.Serve(listener, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/status":
				if r.URL.RawQuery == "json&full" {
					fmt.Fprint(w, `{"pool":"tcp-e2e","processes":[{"pid":42}]}`)
					return
				}
				fmt.Fprint(w, `{"pool":"tcp-e2e","process manager":"dynamic"}`)
			case "/ping":
				fmt.Fprint(w, "pong")
			default:
				http.NotFound(w, r)
			}
		}))
	}()

	pool := Pool{
		Name:         "tcp-e2e",
		Listen:       listener.Addr().String(),
		ListenType:   TCPFastCGI,
		ConfigPath:   "/test/tcp-e2e.conf",
		StatusPath:   "/status",
		PingPath:     "/ping",
		PingResponse: "pong",
	}
	status, err := pool.GetStatus(5)
	if err != nil || status.Pool != "tcp-e2e" || status.ProcessManager != "dynamic" {
		t.Fatalf("TCP FastCGI status failed: status=%+v err=%v", status, err)
	}
	full, err := pool.GetFullStatus(5)
	if err != nil || !strings.Contains(full, `"pid":42`) {
		t.Fatalf("TCP FastCGI full status failed: result=%s err=%v", full, err)
	}
	ping, err := pool.Ping(5)
	if err != nil || ping != 1 {
		t.Fatalf("TCP FastCGI ping failed: result=%d err=%v", ping, err)
	}

	listener.Close()
	select {
	case <-serverDone:
	case <-time.After(2 * time.Second):
		t.Fatal("FastCGI test server did not stop")
	}
}

func TestPHPFPMXPoweredByHeaderIsNotTreatedAsHTTPStatus(t *testing.T) {
	response := &http.Response{
		Status:     "PHP/8.4.23",
		StatusCode: 0,
		Body:       io.NopCloser(strings.NewReader(`{"pool":"php84"}`)),
	}
	body, err := readStatusResponse(response)
	if err != nil {
		t.Fatalf("PHP-FPM CGI headers must not be rejected as an HTTP status: %v", err)
	}
	if string(body) != `{"pool":"php84"}` {
		t.Fatalf("unexpected body: %s", body)
	}
}

func TestPHPVersionFromFastCGIResponse(t *testing.T) {
	tests := []struct {
		name   string
		status string
		header string
		want   string
	}{
		{name: "normal header", status: "200 OK", header: "PHP/8.3.15", want: "8.3.15"},
		{name: "misparsed CGI header", status: "PHP/8.4.23", want: "8.4.23"},
		{name: "header with suffix", header: "PHP/8.2.29; other=value", want: "8.2.29"},
		{name: "unrelated", status: "200 OK", want: ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			response := &http.Response{Status: test.status, Header: make(http.Header)}
			if test.header != "" {
				response.Header.Set("X-Powered-By", test.header)
			}
			if got := phpVersionFromResponse(response); got != test.want {
				t.Fatalf("got %q, want %q", got, test.want)
			}
		})
	}
}

func TestExplicitFastCGIErrorStatusIsRejected(t *testing.T) {
	response := &http.Response{
		Status:     "503 Service Unavailable",
		StatusCode: http.StatusServiceUnavailable,
		Body:       io.NopCloser(strings.NewReader("unavailable")),
	}
	if _, err := readStatusResponse(response); err == nil || !strings.Contains(err.Error(), "503") {
		t.Fatalf("expected explicit FastCGI error status, got %v", err)
	}
}

func TestDiscoveryContinuesAfterPermissionError(t *testing.T) {
	temp := t.TempDir()
	goodPath := filepath.Join(temp, "good.conf")
	badPath := filepath.Join(temp, "denied.conf")
	if err := os.WriteFile(goodPath, []byte("[www]\nlisten=/run/php/good.sock\npm=dynamic\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	loader := func(path string) (*ini.File, error) {
		if canonicalPath(path) == canonicalPath(badPath) {
			return nil, os.ErrPermission
		}
		return ini.Load(path)
	}
	ps := fmt.Sprintf("1 php-fpm: master process (%s)\n2 php-fpm: master process (%s)\n", badPath, goodPath)
	pools, warnings, err := discoverPoolsFromPS([]byte(ps), loader, filepath.Glob)
	if err != nil {
		t.Fatalf("partial discovery must succeed: %v", err)
	}
	if len(pools) != 1 || pools[0].Name != "www" {
		t.Fatalf("expected the readable pool, got %+v", pools)
	}
	if len(warnings) != 1 || !errors.Is(warnings[0], os.ErrPermission) {
		t.Fatalf("expected a permission warning, got %+v", warnings)
	}
}

func TestIncludedPoolPermissionErrorDoesNotHideReadablePools(t *testing.T) {
	temp := t.TempDir()
	poolDir := filepath.Join(temp, "pool.d")
	if err := os.Mkdir(poolDir, 0o700); err != nil {
		t.Fatal(err)
	}
	masterPath := filepath.Join(temp, "php-fpm.conf")
	goodPath := filepath.Join(poolDir, "good.conf")
	badPath := filepath.Join(poolDir, "denied.conf")
	if err := os.WriteFile(masterPath, []byte("[global]\ninclude=pool.d/*.conf\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(goodPath, []byte("[api]\nlisten=/run/php/api.sock\npm=dynamic\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(badPath, []byte("[denied]\nlisten=/run/php/denied.sock\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	loader := func(path string) (*ini.File, error) {
		if canonicalPath(path) == canonicalPath(badPath) {
			return nil, os.ErrPermission
		}
		return ini.Load(path)
	}
	ps := fmt.Sprintf("1 php-fpm: master process (%s)\n", masterPath)
	pools, warnings, err := discoverPoolsFromPS([]byte(ps), loader, filepath.Glob)
	if err != nil || len(pools) != 1 || pools[0].Name != "api" {
		t.Fatalf("readable include was lost: pools=%+v warnings=%+v err=%v", pools, warnings, err)
	}
	if len(warnings) != 1 || !errors.Is(warnings[0], os.ErrPermission) {
		t.Fatalf("expected permission warning for denied include, got %+v", warnings)
	}
}

func TestSocketPermissionErrorContainsPoolContext(t *testing.T) {
	originalDialer := dialFastCGI
	defer func() { dialFastCGI = originalDialer }()
	dialFastCGI = func(network, address string, _ time.Duration) (fastCGIClient, error) {
		if network != "unix" || address != "/run/php/private.sock" {
			t.Fatalf("unexpected endpoint: %s %s", network, address)
		}
		return nil, os.ErrPermission
	}

	pool := Pool{
		Name:         "private",
		Listen:       "/run/php/private.sock",
		ListenType:   UnixFastCGI,
		ConfigPath:   "/etc/php-fpm.d/private.conf",
		StatusPath:   "/status",
		PingPath:     "/ping",
		PingResponse: "pong",
	}
	_, err := pool.GetStatus(5)
	if err == nil {
		t.Fatal("expected permission error")
	}
	message := err.Error()
	for _, expected := range []string{"private", "/run/php/private.sock", "/etc/php-fpm.d/private.conf", "permission denied"} {
		if !strings.Contains(message, expected) {
			t.Fatalf("error %q does not contain %q", message, expected)
		}
	}
}

func TestDiscoveryFailsWhenEveryConfigurationIsUnreadable(t *testing.T) {
	loader := func(string) (*ini.File, error) { return nil, os.ErrPermission }
	pools, warnings, err := discoverPoolsFromPS(
		[]byte("1 php-fpm: master process (/root/php-fpm.conf)\n"),
		loader,
		filepath.Glob,
	)
	if err == nil || len(pools) != 0 || len(warnings) != 1 {
		t.Fatalf("expected complete discovery failure, pools=%+v warnings=%+v err=%v", pools, warnings, err)
	}
}

func TestOndemandPoolIsDiscoveredWithoutWorkerProcess(t *testing.T) {
	temp := t.TempDir()
	configPath := filepath.Join(temp, "php-fpm.conf")
	if err := os.WriteFile(configPath, []byte("[idle]\nlisten=/run/php/idle.sock\npm=ondemand\npm.status_path=/status\nping.path=/ping\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ps := fmt.Sprintf("42 php-fpm: master process (%s)\n", configPath)
	first, warnings, err := discoverPoolsFromPS([]byte(ps), loadINIFile, filepath.Glob)
	if err != nil || len(warnings) != 0 || len(first) != 1 {
		t.Fatalf("ondemand discovery failed: pools=%+v warnings=%+v err=%v", first, warnings, err)
	}
	second, _, err := discoverPoolsFromPS([]byte(ps), loadINIFile, filepath.Glob)
	if err != nil || second[0].ID != first[0].ID {
		t.Fatalf("ondemand ID changed: first=%+v second=%+v err=%v", first, second, err)
	}
	if first[0].ProcessManager != "ondemand" {
		t.Fatalf("process manager not preserved: %+v", first[0])
	}
}

func TestResolvePool(t *testing.T) {
	pools := []Pool{
		{ID: "v1-one", Name: "www", Listen: "/run/php82.sock"},
		{ID: "v1-two", Name: "www", Listen: "/run/php74.sock"},
		{ID: "v1-unique", Name: "api", Listen: "/run/api.sock"},
	}

	pool, err := resolvePool(pools, "v1-two")
	if err != nil || pool.Listen != "/run/php74.sock" {
		t.Fatalf("ID lookup failed: pool=%+v err=%v", pool, err)
	}

	pool, err = resolvePool(pools, "api")
	if err != nil || pool.ID != "v1-unique" {
		t.Fatalf("unique legacy name lookup failed: pool=%+v err=%v", pool, err)
	}

	if _, err = resolvePool(pools, "www"); err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatalf("duplicate legacy name should be rejected, got: %v", err)
	}

	if _, err = resolvePool(pools, "missing"); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("missing selector should be rejected, got: %v", err)
	}
}
