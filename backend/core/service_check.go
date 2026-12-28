package core

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/proxy"

	"valtis-next/backend/state"
)

// ServiceProbeItem reports live reachability and response latency for one popular service.
type ServiceProbeItem struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	OK         bool   `json:"ok"`
	LatencyMs  int    `json:"latencyMs"`
	StatusCode int    `json:"statusCode"`
	Error      string `json:"error,omitempty"`
}

// ServiceCheckReport combines real Exit IP/country lookup with YouTube/Discord/ChatGPT/Telegram probes.
type ServiceCheckReport struct {
	ExitIP      string             `json:"exitIp"`
	Country     string             `json:"country"`
	CountryCode string             `json:"countryCode"`
	ISP         string             `json:"isp"`
	ViaTunnel   bool               `json:"viaTunnel"`
	Mode        string             `json:"mode"`
	CheckedAt   int64              `json:"checkedAt"`
	Services    []ServiceProbeItem `json:"services"`
}

// CheckServicesAvailability measures real Exit IP/geo and reachability of YouTube, Discord, ChatGPT, and Telegram.
// When VALTIS is connected, probes traverse the active tunnel (local SOCKS5/HTTP in proxy modes or OS TUN in TUN mode).
func (s *CoreService) CheckServicesAvailability() (ServiceCheckReport, error) {
	return s.checkServicesWithEndpoints(context.Background(), "", nil)
}

type serviceTarget struct {
	ID   string
	Name string
	URL  string
}

func defaultServiceTargets() []serviceTarget {
	return []serviceTarget{
		{ID: "youtube", Name: "YouTube", URL: "https://www.youtube.com/generate_204"},
		{ID: "discord", Name: "Discord", URL: "https://discord.com/api/v10/gateway"},
		{ID: "chatgpt", Name: "ChatGPT", URL: "https://chatgpt.com/cdn-cgi/trace"},
		{ID: "telegram", Name: "Telegram", URL: "https://api.telegram.org"},
	}
}

func (s *CoreService) buildCheckHTTPClient() (*http.Client, bool, string) {
	connected := s.engine != nil && s.engine.Status().State == state.StateConnected
	mode := "direct"
	var tr *http.Transport

	if connected {
		s.mu.RLock()
		tEng := s.tunnelEng
		mixedPort := s.settings.MixedPort
		cfgMode := s.settings.Mode
		s.mu.RUnlock()

		if tEng != nil {
			st := tEng.Status()
			mode = string(st.ActiveMode)
			if st.ActiveMode != "tun" && st.ActiveMode != "tproxy" {
				var auth *proxy.Auth
				authPrefix := ""
				if u := strings.TrimSpace(st.Config.Username); u != "" {
					auth = &proxy.Auth{User: u, Password: st.Config.Password}
					authPrefix = url.UserPassword(u, st.Config.Password).String() + "@"
				}
				if sysPort := st.ActivePorts["http_sys"]; sysPort > 0 {
					if pu, err := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", sysPort)); err == nil {
						tr = &http.Transport{DisableKeepAlives: true, Proxy: http.ProxyURL(pu)}
					}
				} else if socksPort := st.ActivePorts["socks5"]; socksPort > 0 {
					if dialer, err := proxy.SOCKS5("tcp", fmt.Sprintf("127.0.0.1:%d", socksPort), auth, proxy.Direct); err == nil {
						cd, ok := dialer.(proxy.ContextDialer)
						tr = &http.Transport{
							DisableKeepAlives: true,
							DialContext: func(c context.Context, network, addr string) (net.Conn, error) {
								if ok {
									return cd.DialContext(c, network, addr)
								}
								return dialer.Dial(network, addr)
							},
						}
					}
				} else if httpPort := st.ActivePorts["http"]; httpPort > 0 {
					if pu, err := url.Parse(fmt.Sprintf("http://%s127.0.0.1:%d", authPrefix, httpPort)); err == nil {
						tr = &http.Transport{DisableKeepAlives: true, Proxy: http.ProxyURL(pu)}
					}
				}
			}
		} else if !strings.EqualFold(cfgMode, "tun") && mixedPort > 0 {
			mode = cfgMode
			if dialer, err := proxy.SOCKS5("tcp", fmt.Sprintf("127.0.0.1:%d", mixedPort), nil, proxy.Direct); err == nil {
				cd, ok := dialer.(proxy.ContextDialer)
				tr = &http.Transport{
					DisableKeepAlives: true,
					DialContext: func(c context.Context, network, addr string) (net.Conn, error) {
						if ok {
							return cd.DialContext(c, network, addr)
						}
						return dialer.Dial(network, addr)
					},
				}
			}
		} else {
			mode = cfgMode
		}
	}

	if tr == nil {
		tr = &http.Transport{DisableKeepAlives: true}
	}
	return &http.Client{Transport: tr, Timeout: 5 * time.Second}, connected, mode
}

func (s *CoreService) checkServicesWithEndpoints(ctx context.Context, ipEndpointOverride string, targetsOverride []serviceTarget) (ServiceCheckReport, error) {
	client, viaTunnel, mode := s.buildCheckHTTPClient()
	targets := targetsOverride
	if len(targets) == 0 {
		targets = defaultServiceTargets()
	}

	report := ServiceCheckReport{
		ViaTunnel: viaTunnel,
		Mode:      mode,
		CheckedAt: time.Now().Unix(),
		Services:  make([]ServiceProbeItem, len(targets)),
	}

	var wg sync.WaitGroup

	// 1. Exit IP + country + ISP (HTTPS primary -> HTTPS Cloudflare trace fallback; never plaintext HTTP!)
	wg.Add(1)
	go func() {
		defer wg.Done()
		ipURL := ipEndpointOverride
		if ipURL == "" {
			ipURL = "https://ipwho.is/"
		}
		reqCtx, cancel := context.WithTimeout(ctx, 4500*time.Millisecond)
		defer cancel()
		req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, ipURL, nil)
		if err == nil {
			req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/134.0.0.0 Safari/537.36")
			if resp, rerr := client.Do(req); rerr == nil {
				body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
				_ = resp.Body.Close()
				var ipRes struct {
					Status      string `json:"status"`
					Query       string `json:"query"`
					IP          string `json:"ip"`
					Country     string `json:"country"`
					CountryCode string `json:"countryCode"`
					CountryCode2 string `json:"country_code"`
					ISP         string `json:"isp"`
					Connection  struct {
						ISP string `json:"isp"`
					} `json:"connection"`
				}
				if json.Unmarshal(body, &ipRes) == nil {
					ipVal := firstNonEmpty(strings.TrimSpace(ipRes.Query), strings.TrimSpace(ipRes.IP))
					if net.ParseIP(ipVal) != nil {
						report.ExitIP = ipVal
						report.Country = ipRes.Country
						report.CountryCode = strings.ToUpper(firstNonEmpty(ipRes.CountryCode, ipRes.CountryCode2))
						report.ISP = firstNonEmpty(ipRes.ISP, ipRes.Connection.ISP)
						return
					}
				}
			}
		}
		// Fallback to HTTPS Cloudflare trace
		if ipEndpointOverride == "" {
			req2Ctx, cancel2 := context.WithTimeout(ctx, 3500*time.Millisecond)
			defer cancel2()
			if req2, err2 := http.NewRequestWithContext(req2Ctx, http.MethodGet, "https://www.cloudflare.com/cdn-cgi/trace", nil); err2 == nil {
				req2.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/134.0.0.0 Safari/537.36")
				if resp2, rerr2 := client.Do(req2); rerr2 == nil {
					body, _ := io.ReadAll(io.LimitReader(resp2.Body, 4096))
					_ = resp2.Body.Close()
					for _, line := range strings.Split(string(body), "\n") {
						if strings.HasPrefix(line, "ip=") {
							ipCand := strings.TrimSpace(strings.TrimPrefix(line, "ip="))
							if net.ParseIP(ipCand) != nil {
								report.ExitIP = ipCand
							}
						} else if strings.HasPrefix(line, "loc=") {
							report.CountryCode = strings.ToUpper(strings.TrimSpace(strings.TrimPrefix(line, "loc=")))
						}
					}
				}
			}
		}
	}()

	// 2. Parallel service availability checks
	for i, tgt := range targets {
		wg.Add(1)
		go func(idx int, t serviceTarget) {
			defer wg.Done()
			reqCtx, cancel := context.WithTimeout(ctx, 4500*time.Millisecond)
			defer cancel()
			req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, t.URL, nil)
			if err != nil {
				report.Services[idx] = ServiceProbeItem{ID: t.ID, Name: t.Name, OK: false, Error: err.Error()}
				return
			}
			req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/134.0.0.0 Safari/537.36")
			start := time.Now()
			resp, err := client.Do(req)
			ms := int(time.Since(start).Milliseconds())
			if ms < 1 {
				ms = 1
			}
			if err != nil {
				report.Services[idx] = ServiceProbeItem{
					ID:        t.ID,
					Name:      t.Name,
					OK:        false,
					LatencyMs: -1,
					Error:     shortNetErr(err),
				}
				return
			}
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 512))
			_ = resp.Body.Close()
			// Reject explicit geoblock/censorship HTTP 403 and 451 (12m3)
			ok := resp.StatusCode >= 200 && resp.StatusCode < 400
			if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusMethodNotAllowed {
				ok = true
			}
			report.Services[idx] = ServiceProbeItem{
				ID:         t.ID,
				Name:       t.Name,
				OK:         ok,
				LatencyMs:  ms,
				StatusCode: resp.StatusCode,
			}
		}(i, tgt)
	}

	wg.Wait()
	return report, nil
}

func shortNetErr(err error) string {
	s := err.Error()
	if strings.Contains(strings.ToLower(s), "timeout") || strings.Contains(strings.ToLower(s), "deadline") {
		return "timeout"
	}
	if strings.Contains(strings.ToLower(s), "reset") {
		return "connection reset (DPI)"
	}
	if strings.Contains(strings.ToLower(s), "refused") {
		return "refused"
	}
	if len(s) > 48 {
		return s[:48]
	}
	return s
}
