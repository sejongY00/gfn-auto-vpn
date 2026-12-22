package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type IPInfo struct {
	IP      string
	Country string
}

// fetchPublicIPInfo checks the current egress IP and 2-letter ISO country code.
// Uses Cloudflare trace first (fast, reliable, no rate limit) and falls back to api.country.is.
func fetchPublicIPInfo(ctx context.Context) (IPInfo, error) {
	client := &http.Client{Timeout: 4 * time.Second}

	if info, err := fetchFromCloudflareTrace(ctx, client); err == nil && info.Country != "" {
		return info, nil
	}
	return fetchFromCountryIs(ctx, client)
}

func fetchFromCloudflareTrace(ctx context.Context, client *http.Client) (IPInfo, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://cloudflare.com/cdn-cgi/trace", nil)
	if err != nil {
		return IPInfo{}, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return IPInfo{}, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if err != nil {
		return IPInfo{}, err
	}

	var info IPInfo
	for _, line := range strings.Split(string(body), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "ip=") {
			info.IP = strings.TrimPrefix(line, "ip=")
		} else if strings.HasPrefix(line, "loc=") {
			info.Country = strings.ToUpper(strings.TrimPrefix(line, "loc="))
		}
	}
	if info.Country == "" {
		return IPInfo{}, fmt.Errorf("cloudflare trace에 loc 필드가 없음")
	}
	return info, nil
}

func fetchFromCountryIs(ctx context.Context, client *http.Client) (IPInfo, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.country.is/", nil)
	if err != nil {
		return IPInfo{}, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return IPInfo{}, err
	}
	defer resp.Body.Close()

	var parsed struct {
		IP      string `json:"ip"`
		Country string `json:"country"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&parsed); err != nil {
		return IPInfo{}, err
	}
	return IPInfo{
		IP:      parsed.IP,
		Country: strings.ToUpper(strings.TrimSpace(parsed.Country)),
	}, nil
}

func waitForCountry(ctx context.Context, targetCountry string, timeout time.Duration) (IPInfo, error) {
	deadlineCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	ticker := time.NewTicker(1200 * time.Millisecond)
	defer ticker.Stop()

	var lastInfo IPInfo
	var lastErr error

	for {
		info, err := fetchPublicIPInfo(deadlineCtx)
		if err == nil {
			lastInfo = info
			if strings.EqualFold(info.Country, targetCountry) {
				return info, nil
			}
		} else {
			lastErr = err
		}

		select {
		case <-deadlineCtx.Done():
			if lastInfo.Country != "" {
				return lastInfo, fmt.Errorf("시간 초과 (%s): 현재 감지된 국가=%s (IP=%s), 목표=%s", timeout, lastInfo.Country, lastInfo.IP, targetCountry)
			}
			if lastErr != nil {
				return IPInfo{}, fmt.Errorf("시간 초과 (%s): IP 확인 실패 (%w)", timeout, lastErr)
			}
			return IPInfo{}, fmt.Errorf("시간 초과 (%s)", timeout)
		case <-ticker.C:
		}
	}
}
