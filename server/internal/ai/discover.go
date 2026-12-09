package ai

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

// LocalServer is a model server found on this computer or the local network.
type LocalServer struct {
	Kind    string   `json:"kind"`     // "ollama", "lmstudio" or "openai-compatible"
	BaseURL string   `json:"base_url"` // the value to put in the Base URL setting
	Models  []string `json:"models"`
}

// knownPorts are the usual ports of popular local model servers.
var knownPorts = []struct {
	port int
	kind string
}{
	{11434, "ollama"},
	{1234, "lmstudio"},
	{8000, "openai-compatible"}, // vLLM and others
}

// Discover looks for local model servers on host (default "localhost") at the usual ports.
// Only loopback and private network addresses are allowed, so this can never be used to
// probe the public internet or cloud metadata services from the server.
func Discover(ctx context.Context, host string) ([]LocalServer, error) {
	host = strings.TrimSpace(host)
	if host == "" {
		host = "localhost"
	}
	if err := checkPrivateHost(ctx, host); err != nil {
		return nil, err
	}
	client := &http.Client{Timeout: 3 * time.Second}

	var (
		mu    sync.Mutex
		found []LocalServer
		wg    sync.WaitGroup
	)
	for _, kp := range knownPorts {
		wg.Add(1)
		go func(port int, kind string) {
			defer wg.Done()
			base := fmt.Sprintf("http://%s/v1", net.JoinHostPort(host, fmt.Sprint(port)))
			p := &openAICompat{settings: Settings{Provider: ProviderLocal, BaseURL: base}, http: client}
			models, err := p.ListModels(ctx)
			if err != nil || len(models) == 0 {
				return
			}
			sort.Strings(models)
			mu.Lock()
			found = append(found, LocalServer{Kind: kind, BaseURL: base, Models: models})
			mu.Unlock()
		}(kp.port, kp.kind)
	}
	wg.Wait()
	sort.Slice(found, func(i, j int) bool { return found[i].BaseURL < found[j].BaseURL })
	return found, nil
}

// checkPrivateHost resolves host and fails unless every address is loopback or private.
func checkPrivateHost(ctx context.Context, host string) error {
	if strings.ContainsAny(host, "/@?#") {
		return errors.New("enter a host name or IP address only, without http:// or a path")
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil || len(ips) == 0 {
		return fmt.Errorf("could not find host %q", host)
	}
	for _, ip := range ips {
		if !IsPrivateIP(ip.IP) {
			return fmt.Errorf("%s is not a local or private network address", host)
		}
	}
	return nil
}

// IsPrivateIP reports whether ip is loopback or in a private range (10.x, 172.16–31.x,
// 192.168.x, fc00::/7). Link-local addresses such as 169.254.169.254 (cloud metadata)
// are deliberately not allowed.
func IsPrivateIP(ip net.IP) bool {
	if ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() {
		return false
	}
	return ip.IsLoopback() || ip.IsPrivate()
}
