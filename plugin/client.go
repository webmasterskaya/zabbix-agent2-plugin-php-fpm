package plugin

import (
	"fmt"
	"net"
	"net/http"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"git.zabbix.com/ap/plugin-support/zbxerr"
	fcgiclient "github.com/tomasen/fcgi_client"
	"gopkg.in/ini.v1"
)

type fastCGIClient interface {
	Get(map[string]string) (*http.Response, error)
	Close()
}

type fastCGIDialer func(network, address string, timeout time.Duration) (fastCGIClient, error)

type fastCGIResponseBody struct {
	body   httpBody
	client fastCGIClient
}

type httpBody interface {
	Read([]byte) (int, error)
	Close() error
}

func (b *fastCGIResponseBody) Read(data []byte) (int, error) {
	return b.body.Read(data)
}

func (b *fastCGIResponseBody) Close() error {
	err := b.body.Close()
	b.client.Close()
	return err
}

func defaultFastCGIDialer(network, address string, timeout time.Duration) (fastCGIClient, error) {
	return fcgiclient.DialTimeout(network, address, timeout)
}

var dialFastCGI fastCGIDialer = defaultFastCGIDialer

func fcgiRequest(network, address, path, query string, timeout int) (*http.Response, error) {
	return fcgiRequestWithDialer(network, address, path, query, timeout, dialFastCGI)
}

func fcgiRequestWithDialer(
	network, address, path, query string,
	timeout int,
	dial fastCGIDialer,
) (*http.Response, error) {
	requestURI := path
	if query != "" {
		requestURI += "?" + query
	}

	opts := map[string]string{
		"GATEWAY_INTERFACE": "CGI/1.1",
		"REQUEST_METHOD":    "GET",
		"REQUEST_URI":       requestURI,
		"SCRIPT_NAME":       path,
		"SCRIPT_FILENAME":   path,
		"DOCUMENT_URI":      path,
		"QUERY_STRING":      query,
		"SERVER_PROTOCOL":   "HTTP/1.1",
		"SERVER_NAME":       "localhost",
		"SERVER_PORT":       "0",
		"SERVER_SOFTWARE":   "zabbix-agent2-plugin-php-fpm",
		"REMOTE_ADDR":       "127.0.0.1",
		"REMOTE_PORT":       "0",
	}

	client, err := dial(network, address, time.Duration(timeout)*time.Second)
	if err != nil {
		return nil, fmt.Errorf("connect FastCGI over %s to %s: %w", network, address, err)
	}

	resp, err := client.Get(opts)
	if err != nil {
		client.Close()
		return nil, fmt.Errorf("query FastCGI over %s at %s: %w", network, address, err)
	}
	resp.Body = &fastCGIResponseBody{body: resp.Body, client: client}

	return resp, nil
}

type iniLoader func(path string) (*ini.File, error)
type pathGlobber func(pattern string) ([]string, error)

func loadINIFile(path string) (*ini.File, error) {
	return ini.Load(path)
}

func getPools() ([]Pool, []error, error) {
	cmd := exec.Command("ps", "ax")
	output, err := cmd.CombinedOutput()
	if err != nil {
		return nil, nil, zbxerr.ErrorCannotFetchData.Wrap(
			fmt.Errorf("execute ps ax: %w", err),
		)
	}

	return discoverPoolsFromPS(output, loadINIFile, filepath.Glob)
}

func discoverPoolsFromPS(output []byte, load iniLoader, glob pathGlobber) ([]Pool, []error, error) {
	reFPMConf := regexp.MustCompile(`\(([^)]+)\)`)
	warnings := make([]error, 0)
	poolsByID := make(map[string]Pool)
	loadedMasters := make(map[string]struct{})
	masterCount := 0

	for _, line := range strings.Split(string(output), "\n") {
		if !strings.Contains(line, "php-fpm: master process") {
			continue
		}
		masterCount++
		match := reFPMConf.FindStringSubmatch(line)
		if len(match) < 2 {
			warnings = append(warnings, fmt.Errorf("cannot extract PHP-FPM configuration path from process %q", strings.TrimSpace(line)))
			continue
		}

		configPath := canonicalPath(strings.TrimSpace(match[1]))
		if _, exists := loadedMasters[configPath]; exists {
			continue
		}
		loadedMasters[configPath] = struct{}{}
		phpCfg, err := load(configPath)
		if err != nil {
			warnings = append(warnings, fmt.Errorf("cannot read master configuration %q: %w", configPath, err))
			continue
		}

		collectConfigPools(configPath, phpCfg, load, glob, poolsByID, &warnings)
	}

	pools := make([]Pool, 0, len(poolsByID))
	for _, pool := range poolsByID {
		pools = append(pools, pool)
	}
	sort.Slice(pools, func(i, j int) bool {
		if pools[i].ConfigPath != pools[j].ConfigPath {
			return pools[i].ConfigPath < pools[j].ConfigPath
		}
		if pools[i].Name != pools[j].Name {
			return pools[i].Name < pools[j].Name
		}
		return pools[i].Listen < pools[j].Listen
	})

	if masterCount > 0 && len(pools) == 0 && len(warnings) > 0 {
		return nil, warnings, fmt.Errorf("no usable PHP-FPM pools discovered; first error: %w", warnings[0])
	}

	return pools, warnings, nil
}

func collectConfigPools(
	configPath string,
	cfg *ini.File,
	load iniLoader,
	glob pathGlobber,
	pools map[string]Pool,
	warnings *[]error,
) {
	for _, section := range cfg.Sections() {
		if section.Name() != "DEFAULT" && section.Name() != "global" {
			addPool(configPath, section, pools, warnings)
			continue
		}

		if !section.HasKey("include") {
			continue
		}
		pattern := strings.TrimSpace(section.Key("include").Value())
		if pattern == "" {
			continue
		}
		if !filepath.IsAbs(pattern) {
			pattern = filepath.Join(filepath.Dir(configPath), pattern)
		}
		matches, err := glob(pattern)
		if err != nil {
			*warnings = append(*warnings, fmt.Errorf("expand include %q from %q: %w", pattern, configPath, err))
			continue
		}
		if len(matches) == 0 {
			*warnings = append(*warnings, fmt.Errorf("include %q from %q matched no files", pattern, configPath))
			continue
		}
		sort.Strings(matches)
		for _, match := range matches {
			includePath := canonicalPath(strings.TrimSpace(match))
			poolCfg, err := load(includePath)
			if err != nil {
				*warnings = append(*warnings, fmt.Errorf("cannot read pool configuration %q: %w", includePath, err))
				continue
			}
			for _, poolSection := range poolCfg.Sections() {
				if poolSection.Name() == "DEFAULT" || poolSection.Name() == "global" {
					continue
				}
				addPool(includePath, poolSection, pools, warnings)
			}
		}
	}
}

func addPool(configPath string, section *ini.Section, pools map[string]Pool, warnings *[]error) {
	pool, err := extractPoolFromConfig(configPath, section.Name(), section.Keys())
	if err != nil {
		*warnings = append(*warnings, fmt.Errorf("ignore pool %q from %q: %w", section.Name(), configPath, err))
		return
	}
	if pool.Name == "" || pool.Listen == "" {
		return
	}
	pools[pool.ID] = pool
}

func extractPoolFromConfig(path, name string, keys []*ini.Key) (Pool, error) {
	values := make(map[string]string, len(keys))
	for _, key := range keys {
		values[key.Name()] = strings.TrimSpace(key.Value())
	}

	pool := Pool{
		Name:           strings.TrimSpace(name),
		ConfigPath:     canonicalPath(path),
		StatusPath:     normalizeEndpointPath(values["pm.status_path"], "/status"),
		PingPath:       normalizeEndpointPath(values["ping.path"], "/ping"),
		PingResponse:   values["ping.response"],
		ProcessManager: strings.ToLower(values["pm"]),
	}
	if pool.PingResponse == "" {
		pool.PingResponse = "pong"
	}

	listen, kind, err := normalizeListener(values["listen"], values["prefix"], pool.Name)
	if err != nil {
		return Pool{}, err
	}
	pool.Listen = listen
	pool.ListenType = kind
	pool.ID = poolID(pool.Name, pool.Listen, pool.ConfigPath)

	return pool, nil
}

func normalizeListener(raw, prefix, poolName string) (string, listenType, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", UnixFastCGI, fmt.Errorf("listen is empty")
	}

	if port, err := strconv.Atoi(raw); err == nil {
		if port < 1 || port > 65535 {
			return "", TCPFastCGI, fmt.Errorf("TCP port %d is outside 1..65535", port)
		}
		return net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), TCPFastCGI, nil
	}

	if host, portText, err := net.SplitHostPort(raw); err == nil {
		port, portErr := strconv.Atoi(portText)
		if portErr != nil || port < 1 || port > 65535 {
			return "", TCPFastCGI, fmt.Errorf("invalid TCP port %q", portText)
		}
		switch host {
		case "", "*", "0.0.0.0":
			host = "127.0.0.1"
		case "::":
			host = "::1"
		}
		return net.JoinHostPort(host, portText), TCPFastCGI, nil
	}

	if strings.Contains(raw, ":") && !strings.ContainsAny(raw, `/\\`) {
		return "", TCPFastCGI, fmt.Errorf("invalid TCP listener %q; IPv6 addresses must use [address]:port", raw)
	}

	prefix = strings.ReplaceAll(strings.TrimSpace(prefix), "$pool", poolName)
	if prefix != "" && !filepath.IsAbs(raw) {
		raw = filepath.Join(prefix, raw)
	}
	return filepath.Clean(raw), UnixFastCGI, nil
}

func normalizeEndpointPath(value, fallback string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return fallback
	}
	if !strings.HasPrefix(value, "/") {
		return "/" + value
	}
	return value
}

func canonicalPath(path string) string {
	if absolute, err := filepath.Abs(path); err == nil {
		path = absolute
	}
	return filepath.Clean(path)
}
