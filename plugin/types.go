package plugin

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"

	"git.zabbix.com/ap/plugin-support/zbxerr"
)

const maxStatusResponseSize = 16 << 20

type unixTime int64
type listenType int

const (
	UnixFastCGI listenType = iota
	TCPFastCGI
)

func (t listenType) network() (string, error) {
	switch t {
	case UnixFastCGI:
		return "unix", nil
	case TCPFastCGI:
		return "tcp", nil
	default:
		return "", fmt.Errorf("unsupported listener type %d", t)
	}
}

type Pool struct {
	ID             string
	Name           string
	Listen         string
	ListenType     listenType
	ConfigPath     string
	StatusPath     string
	PingPath       string
	PingResponse   string
	ProcessManager string
}

type PoolDiscovery struct {
	ID             string     `json:"{#POOL_ID}"`
	Name           string     `json:"{#NAME}"`
	Listen         string     `json:"{#LISTEN}"`
	ListenType     listenType `json:"{#LISTEN_TYPE}"`
	ConfigPath     string     `json:"{#CONFIG_PATH}"`
	StatusPath     string     `json:"{#STATUS_PATH}"`
	PingPath       string     `json:"{#PING_PATH}"`
	ProcessManager string     `json:"{#PROCESS_MANAGER}"`
}

// poolID returns a stable, versioned identifier for a configured pool instance.
// A pool name is not sufficient because different PHP-FPM masters commonly use
// the same section name (for example, "www").
func poolID(name, listen, configPath string) string {
	configPath = filepath.ToSlash(filepath.Clean(strings.TrimSpace(configPath)))
	listen = strings.TrimSpace(listen)
	if strings.Contains(listen, "/") || strings.Contains(listen, `\`) {
		listen = filepath.ToSlash(filepath.Clean(listen))
	}

	sum := sha256.Sum256([]byte("phpfpm-pool-v1\x00" + configPath + "\x00" + strings.TrimSpace(name) + "\x00" + listen))

	return fmt.Sprintf("v1-%x", sum[:16])
}

type PoolStatus struct {
	Pool               string   `json:"pool"`
	ProcessManager     string   `json:"process manager"`
	StartTime          unixTime `json:"start time"`
	StartSince         int      `json:"start since"`
	AcceptedConn       int      `json:"accepted conn"`
	ListenQueue        int      `json:"listen queue"`
	MaxListenQueue     int      `json:"max listen queue"`
	ListenQueueLen     int      `json:"listen queue len"`
	IdleProcesses      int      `json:"idle processes"`
	ActiveProcesses    int      `json:"active processes"`
	TotalProcesses     int      `json:"total processes"`
	MaxActiveProcesses int      `json:"max active processes"`
	MaxChildrenReached int      `json:"max children reached"`
	SlowRequests       int      `json:"slow requests"`
	MemoryPeak         *int64   `json:"memory peak,omitempty"`
}

func (p *Pool) GetStatus(timeout int) (*PoolStatus, error) {
	body, _, err := p.getStatusJSON(timeout, false)
	if err != nil {
		return nil, err
	}

	var status PoolStatus
	if err = json.Unmarshal(body, &status); err != nil {
		return nil, zbxerr.ErrorCannotUnmarshalJSON.Wrap(err)
	}

	return &status, nil
}

// GetFullStatus returns PHP-FPM's full JSON unchanged so version-specific and
// per-process fields are not silently discarded by a fixed Go structure.
func (p *Pool) GetFullStatus(timeout int) (string, error) {
	body, _, err := p.getStatusJSON(timeout, true)
	if err != nil {
		return "", err
	}
	if !json.Valid(body) {
		return "", zbxerr.ErrorCannotUnmarshalJSON.Wrap(errors.New("PHP-FPM returned invalid JSON"))
	}

	return string(body), nil
}

func (p *Pool) getFullStatusWithVersion(timeout int) (string, string, error) {
	body, version, err := p.getStatusJSON(timeout, true)
	if err != nil {
		return "", "", err
	}
	if !json.Valid(body) {
		return "", "", zbxerr.ErrorCannotUnmarshalJSON.Wrap(errors.New("PHP-FPM returned invalid JSON"))
	}
	return string(body), version, nil
}

func (p *Pool) getStatusJSON(timeout int, full bool) ([]byte, string, error) {
	query := "json"
	if full {
		query = "json&full"
	}

	resp, err := p.request(p.StatusPath, query, timeout)
	if err != nil {
		return nil, "", zbxerr.ErrorCannotFetchData.Wrap(err)
	}
	version := phpVersionFromResponse(resp)
	body, err := readStatusResponse(resp)
	return body, version, err
}

func (p *Pool) Ping(timeout int) (int, error) {
	resp, err := p.request(p.PingPath, "", timeout)
	if err != nil {
		return 0, zbxerr.ErrorCannotFetchData.Wrap(err)
	}
	body, err := readStatusResponse(resp)
	if err != nil {
		return 0, err
	}

	if strings.TrimSpace(string(body)) == p.PingResponse {
		return 1, nil
	}
	return 0, nil
}

func (p *Pool) request(path, query string, timeout int) (*http.Response, error) {
	if path == "" {
		return nil, fmt.Errorf("pool %q has no configured endpoint path", p.Name)
	}
	network, err := p.ListenType.network()
	if err != nil {
		return nil, err
	}
	resp, err := fcgiRequest(network, p.Listen, path, query, timeout)
	if err != nil {
		return nil, fmt.Errorf("pool %q (%s, config %s): %w", p.Name, p.Listen, p.ConfigPath, err)
	}
	return resp, nil
}

func readStatusResponse(resp *http.Response) ([]byte, error) {
	defer resp.Body.Close()
	// FastCGI uses CGI headers rather than an HTTP status line. Some PHP-FPM
	// builds emit X-Powered-By first; fcgi_client then stores its value (for
	// example, "PHP/8.4.23") in resp.Status and leaves StatusCode as zero.
	// Validate only an explicit numeric CGI Status header and otherwise read the
	// response body normally.
	if resp.StatusCode >= 100 && (resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices) {
		return nil, zbxerr.ErrorCannotFetchData.Wrap(fmt.Errorf("PHP-FPM returned FastCGI status %s", resp.Status))
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxStatusResponseSize+1))
	if err != nil {
		return nil, zbxerr.ErrorCannotFetchData.Wrap(err)
	}
	if len(body) > maxStatusResponseSize {
		return nil, zbxerr.ErrorCannotFetchData.Wrap(fmt.Errorf("PHP-FPM response exceeds %d bytes", maxStatusResponseSize))
	}
	return body, nil
}

func phpVersionFromResponse(resp *http.Response) string {
	if resp == nil {
		return ""
	}
	if version := parsePHPVersion(resp.Header.Get("X-Powered-By")); version != "" {
		return version
	}
	// fcgi_client can interpret the first `X-Powered-By: PHP/x.y.z` CGI
	// header as a pseudo HTTP status and store only its value here.
	return parsePHPVersion(resp.Status)
}

func parsePHPVersion(value string) string {
	value = strings.TrimSpace(value)
	index := strings.Index(strings.ToUpper(value), "PHP/")
	if index == -1 {
		return ""
	}
	version := value[index+len("PHP/"):]
	if end := strings.IndexAny(version, " \t\r\n;,"); end >= 0 {
		version = version[:end]
	}
	version = strings.TrimSpace(version)
	for _, char := range version {
		if (char < '0' || char > '9') && char != '.' && char != '-' && char != '_' {
			return ""
		}
	}
	return version
}
