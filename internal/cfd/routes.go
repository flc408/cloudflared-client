package cfd

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
)

const defaultAPIBase = "https://api.cloudflare.com/client/v4"

type originToken struct {
	AccountID string `json:"accountID"`
	ZoneID    string `json:"zoneID"`
	APIToken  string `json:"apiToken"`
}

type OriginInfo struct {
	AccountID string
	ZoneID    string
}

func InspectOriginCert(path string) (OriginInfo, error) {
	tok, err := parseOriginToken(path)
	if err != nil {
		return OriginInfo{}, err
	}
	return OriginInfo{AccountID: tok.AccountID, ZoneID: tok.ZoneID}, nil
}

func parseOriginToken(path string) (originToken, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return originToken{}, err
	}
	var payload strings.Builder
	inBlock := false
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "-----BEGIN"):
			inBlock = true
		case strings.HasPrefix(line, "-----END"):
			inBlock = false
		case inBlock:
			payload.WriteString(line)
		}
	}
	if payload.Len() == 0 {
		return originToken{}, errors.New("cert.pem 格式无效")
	}
	decoded, err := base64.StdEncoding.DecodeString(payload.String())
	if err != nil {
		return originToken{}, errors.New("cert.pem 解析失败")
	}
	var tok originToken
	if err := json.Unmarshal(decoded, &tok); err != nil {
		return originToken{}, errors.New("cert.pem 内容无效")
	}
	if tok.ZoneID == "" || tok.APIToken == "" {
		return originToken{}, errors.New("cert.pem 缺少账户信息，请重新登录授权")
	}
	return tok, nil
}

type dnsRecord struct {
	Name    string `json:"name"`
	Type    string `json:"type"`
	Content string `json:"content"`
}

type dnsResponse struct {
	Success bool `json:"success"`
	Errors  []struct {
		Message string `json:"message"`
	} `json:"errors"`
	Result     []dnsRecord `json:"result"`
	ResultInfo struct {
		TotalPages int `json:"total_pages"`
	} `json:"result_info"`
}

type apiError struct {
	Message string `json:"message"`
}

type zoneDetailResponse struct {
	Success bool       `json:"success"`
	Errors  []apiError `json:"errors"`
	Result  struct {
		Name string `json:"name"`
	} `json:"result"`
}

type zoneListResponse struct {
	Success bool       `json:"success"`
	Errors  []apiError `json:"errors"`
	Result  []struct {
		Name string `json:"name"`
	} `json:"result"`
	ResultInfo struct {
		TotalPages int `json:"total_pages"`
	} `json:"result_info"`
}

func apiErrMessage(errs []apiError) string {
	if len(errs) > 0 && errs[0].Message != "" {
		return errs[0].Message
	}
	return "未知错误"
}

func getCloudflareJSON(ctx context.Context, hc *http.Client, endpoint, token string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	resp, err := hc.Do(req)
	if err != nil {
		return err
	}
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	resp.Body.Close()
	if readErr != nil {
		return readErr
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var payload struct {
			Errors []apiError `json:"errors"`
		}
		if json.Unmarshal(body, &payload) == nil && len(payload.Errors) > 0 && payload.Errors[0].Message != "" {
			return fmt.Errorf("HTTP %d：%s", resp.StatusCode, payload.Errors[0].Message)
		}
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if err := json.Unmarshal(body, out); err != nil {
		return errors.New("响应无法解析")
	}
	return nil
}

func (c Client) ZoneNames(ctx context.Context) ([]string, error) {
	tok, err := parseOriginToken(c.CertPath)
	if err != nil {
		return nil, err
	}
	base := strings.TrimRight(c.APIBase, "/")
	if base == "" {
		base = defaultAPIBase
	}
	hc := c.HTTPClient
	if hc == nil {
		hc = &http.Client{Timeout: 15 * time.Second}
	}
	names := map[string]bool{}
	var detailErr, listErr error
	if tok.ZoneID != "" {
		var payload zoneDetailResponse
		err := getCloudflareJSON(ctx, hc, fmt.Sprintf("%s/zones/%s", base, url.PathEscape(tok.ZoneID)), tok.APIToken, &payload)
		switch {
		case err != nil:
			detailErr = fmt.Errorf("读取 Cloudflare 域名失败：%w", err)
		case !payload.Success:
			detailErr = fmt.Errorf("读取 Cloudflare 域名失败：%s", apiErrMessage(payload.Errors))
		case strings.TrimSpace(payload.Result.Name) != "":
			names[strings.ToLower(strings.TrimSpace(payload.Result.Name))] = true
		}
	}
	if tok.AccountID != "" {
		for page := 1; ; page++ {
			q := url.Values{}
			q.Set("account.id", tok.AccountID)
			q.Set("per_page", "50")
			q.Set("page", strconv.Itoa(page))
			endpoint := fmt.Sprintf("%s/zones?%s", base, q.Encode())
			var payload zoneListResponse
			err := getCloudflareJSON(ctx, hc, endpoint, tok.APIToken, &payload)
			if err != nil {
				listErr = fmt.Errorf("读取 Cloudflare 域名列表失败：%w", err)
				break
			}
			if !payload.Success {
				listErr = fmt.Errorf("读取 Cloudflare 域名列表失败：%s", apiErrMessage(payload.Errors))
				break
			}
			for _, zone := range payload.Result {
				if name := strings.ToLower(strings.TrimSpace(zone.Name)); name != "" {
					names[name] = true
				}
			}
			if payload.ResultInfo.TotalPages <= page || page >= 20 {
				break
			}
		}
	}
	if len(names) == 0 {
		if listErr != nil {
			return nil, listErr
		}
		if detailErr != nil {
			return nil, detailErr
		}
		return []string{}, nil
	}
	out := make([]string, 0, len(names))
	for name := range names {
		out = append(out, name)
	}
	sort.Strings(out)
	return out, nil
}

func (c Client) RouteHostnames(ctx context.Context) (map[string][]string, error) {
	tok, err := parseOriginToken(c.CertPath)
	if err != nil {
		return nil, err
	}
	base := strings.TrimRight(c.APIBase, "/")
	if base == "" {
		base = defaultAPIBase
	}
	hc := c.HTTPClient
	if hc == nil {
		hc = &http.Client{Timeout: 15 * time.Second}
	}
	out := map[string][]string{}
	for page := 1; ; page++ {
		q := url.Values{}
		q.Set("type", "CNAME")
		q.Set("per_page", "100")
		q.Set("page", strconv.Itoa(page))
		endpoint := fmt.Sprintf("%s/zones/%s/dns_records?%s", base, url.PathEscape(tok.ZoneID), q.Encode())
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+tok.APIToken)
		req.Header.Set("Accept", "application/json")
		resp, err := hc.Do(req)
		if err != nil {
			return nil, fmt.Errorf("读取 Cloudflare DNS 记录失败：%w", err)
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		resp.Body.Close()
		if readErr != nil {
			return nil, fmt.Errorf("读取 Cloudflare DNS 记录失败：%w", readErr)
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return nil, fmt.Errorf("读取 Cloudflare DNS 记录失败（HTTP %d）", resp.StatusCode)
		}
		var payload dnsResponse
		if err := json.Unmarshal(body, &payload); err != nil {
			return nil, errors.New("读取 Cloudflare DNS 记录失败：响应无法解析")
		}
		if !payload.Success {
			msg := "未知错误"
			if len(payload.Errors) > 0 && payload.Errors[0].Message != "" {
				msg = payload.Errors[0].Message
			}
			return nil, fmt.Errorf("读取 Cloudflare DNS 记录失败：%s", msg)
		}
		const suffix = ".cfargotunnel.com"
		for _, rec := range payload.Result {
			if !strings.EqualFold(rec.Type, "CNAME") {
				continue
			}
			content := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(rec.Content)), ".")
			if !strings.HasSuffix(content, suffix) {
				continue
			}
			id := strings.TrimSuffix(content, suffix)
			out[id] = append(out[id], rec.Name)
		}
		if payload.ResultInfo.TotalPages <= page {
			break
		}
	}
	for id := range out {
		sort.Strings(out[id])
	}
	return out, nil
}
