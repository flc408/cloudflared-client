//go:build windows

package cloudns

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

const defaultBaseURL = "https://api.cloudns.net"

type Client struct {
	BaseURL    string
	HTTPClient *http.Client
}

type Record struct {
	ID     string `json:"id"`
	Host   string `json:"host"`
	Type   string `json:"type"`
	Target string `json:"target"`
	TTL    int    `json:"ttl"`
	Status string `json:"status"`
}

func (c Client) base() string {
	base := strings.TrimRight(c.BaseURL, "/")
	if base == "" {
		return defaultBaseURL
	}
	return base
}

func (c Client) httpClient() *http.Client {
	if c.HTTPClient != nil {
		return c.HTTPClient
	}
	return &http.Client{Timeout: 20 * time.Second}
}

func (c Client) post(ctx context.Context, path string, form url.Values) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base()+path, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, fmt.Errorf("ClouDNS 请求失败：%w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, fmt.Errorf("ClouDNS 响应读取失败：%w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("ClouDNS 请求失败（HTTP %d）", resp.StatusCode)
	}
	return body, nil
}

func credentialsForm(authID, password string) url.Values {
	v := url.Values{}
	v.Set("auth-id", authID)
	v.Set("auth-password", password)
	return v
}

func apiFailure(body []byte) error {
	var payload struct {
		Status            string `json:"status"`
		StatusDescription string `json:"statusDescription"`
	}
	if json.Unmarshal(body, &payload) != nil {
		return nil
	}
	if strings.EqualFold(payload.Status, "Failed") {
		msg := payload.StatusDescription
		if msg == "" {
			msg = "未知错误"
		}
		return errors.New("ClouDNS：" + msg)
	}
	return nil
}

func (c Client) ListZones(ctx context.Context, authID, password string) ([]string, error) {
	body, err := c.post(ctx, "/dns/list-zones.json", credentialsForm(authID, password))
	if err != nil {
		return nil, err
	}
	if err := apiFailure(body); err != nil {
		return nil, err
	}
	var raw any
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, errors.New("ClouDNS 域名列表响应无法解析")
	}
	zones := map[string]bool{}
	addZone := func(name string) {
		name = strings.ToLower(strings.TrimSpace(strings.TrimSuffix(name, ".")))
		if name != "" {
			zones[name] = true
		}
	}
	switch v := raw.(type) {
	case []any:
		for _, item := range v {
			switch entry := item.(type) {
			case string:
				addZone(entry)
			case map[string]any:
				for _, key := range []string{"name", "zone", "domain"} {
					if name, ok := entry[key].(string); ok {
						addZone(name)
					}
				}
			}
		}
	case map[string]any:
		for key, value := range v {
			if key == "status" || key == "statusDescription" {
				continue
			}
			if name, ok := value.(string); ok {
				addZone(name)
			}
		}
	}
	out := make([]string, 0, len(zones))
	for name := range zones {
		out = append(out, name)
	}
	sort.Strings(out)
	return out, nil
}

func (c Client) ListRecords(ctx context.Context, authID, password, zone string) ([]Record, error) {
	form := credentialsForm(authID, password)
	form.Set("domain-name", strings.TrimSpace(strings.ToLower(zone)))
	form.Set("rows-per-page", "100")
	form.Set("page", "1")
	body, err := c.post(ctx, "/dns/records.json", form)
	if err != nil {
		return nil, err
	}
	if err := apiFailure(body); err != nil {
		return nil, err
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, errors.New("ClouDNS 记录响应无法解析")
	}
	records := make([]Record, 0, len(raw))
	for id, value := range raw {
		var item map[string]any
		dec := json.NewDecoder(strings.NewReader(string(value)))
		dec.UseNumber()
		if err := dec.Decode(&item); err != nil {
			continue
		}
		r := Record{
			ID:     id,
			Host:   stringValue(item["host"]),
			Type:   strings.ToUpper(stringValue(item["type"])),
			Target: stringValue(item["record"]),
			TTL:    intValue(item["ttl"]),
			Status: stringValue(item["status"]),
		}
		if r.Type != "CNAME" {
			continue
		}
		records = append(records, r)
	}
	sort.Slice(records, func(i, j int) bool {
		if records[i].Host == records[j].Host {
			return records[i].ID < records[j].ID
		}
		return records[i].Host < records[j].Host
	})
	return records, nil
}

func (c Client) AddCNAME(ctx context.Context, authID, password, zone, host, target string, ttl int) error {
	zone = strings.TrimSpace(strings.ToLower(zone))
	host = strings.TrimSpace(strings.TrimSuffix(strings.ToLower(host), "."))
	target = strings.TrimSuffix(strings.TrimSpace(target), ".")
	if zone == "" || host == "" || target == "" {
		return errors.New("域名、主机记录和 CNAME 目标都不能为空")
	}
	if ttl <= 0 {
		ttl = 3600
	}
	form := credentialsForm(authID, password)
	form.Set("domain-name", zone)
	form.Set("record-type", "CNAME")
	form.Set("host", host)
	form.Set("record", target)
	form.Set("ttl", strconv.Itoa(ttl))
	body, err := c.post(ctx, "/dns/add-record.json", form)
	if err != nil {
		return err
	}
	return apiFailure(body)
}

func (c Client) DeleteRecord(ctx context.Context, authID, password, zone, recordID string) error {
	if strings.TrimSpace(recordID) == "" {
		return errors.New("缺少记录 ID")
	}
	form := credentialsForm(authID, password)
	form.Set("domain-name", strings.TrimSpace(strings.ToLower(zone)))
	form.Set("record-id", recordID)
	body, err := c.post(ctx, "/dns/delete-record.json", form)
	if err != nil {
		return err
	}
	return apiFailure(body)
}

func stringValue(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case json.Number:
		return t.String()
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	case nil:
		return ""
	default:
		return fmt.Sprint(t)
	}
}

func intValue(v any) int {
	n, _ := strconv.Atoi(stringValue(v))
	return n
}