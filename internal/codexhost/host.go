package codexhost

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/creeper-crew/codex2api-model-attribution/internal/detector"
	"github.com/creeper-crew/codex2api-model-attribution/internal/host"
	lmfpd "github.com/Ikaleio/lm-detector/sdk/go"
)

const PinHeader = "X-Codex2API-Account-ID"

type Config struct {
	BaseURL        string
	AdminKey       string
	ExecutionKey   string
	ExecutionKeyID int64
}

type Host struct {
	config Config
	client *http.Client
}

type account struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Email       string `json:"email"`
	Type        string `json:"account_type"`
	Upstream    string `json:"upstream_type"`
	Enabled     bool   `json:"enabled"`
	Locked      bool   `json:"locked"`
	Status      string `json:"status"`
	Claude      bool   `json:"claude_api"`
	Grok        bool   `json:"grok_api"`
	Antigravity bool   `json:"antigravity_api"`
	Kiro        bool   `json:"kiro_api"`
	Responses   bool   `json:"openai_responses_api"`
}

func New(c Config) (*Host, error) {
	u, err := url.Parse(c.BaseURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return nil, errors.New("codex2api 地址必须是本机根地址")
	}
	if u.Hostname() != "127.0.0.1" && u.Hostname() != "localhost" && u.Hostname() != "::1" {
		return nil, errors.New("codex2api 仅允许经回环地址或现有 SSH 隧道连接")
	}
	if c.AdminKey == "" || c.ExecutionKey == "" || c.ExecutionKeyID <= 0 {
		return nil, errors.New("需要管理凭据与专用固定账号测试 Key")
	}
	c.BaseURL = strings.TrimRight(c.BaseURL, "/")
	return &Host{config: c, client: &http.Client{Transport: &http.Transport{Proxy: nil, ResponseHeaderTimeout: 30 * time.Second, IdleConnTimeout: 60 * time.Second}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

func (h *Host) Ready() bool { return h.config.ExecutionKey != "" && h.config.AdminKey != "" }

// Authorization is checked before the application handler. Never learn keys
// from arbitrary requests, or copy provider credentials out of codex2api.
func (h *Host) RememberKey(string) {}
func (h *Host) Authorized(key string) bool {
	return key != "" && subtle.ConstantTimeCompare([]byte(key), []byte(h.config.AdminKey)) == 1
}

func (h *Host) admin(ctx context.Context, path string, out any) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, h.config.BaseURL+path, nil)
	if err != nil {
		return errors.New("管理请求地址无效")
	}
	req.Header.Set("Authorization", "Bearer "+h.config.AdminKey)
	resp, err := h.client.Do(req)
	if err != nil {
		return errors.New("无法连接 codex2api 管理接口，请检查现有隧道")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("codex2api 管理接口返回 HTTP %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return errors.New("管理接口响应中断")
	}
	if json.Unmarshal(b, out) != nil {
		return errors.New("codex2api 管理接口格式无效")
	}
	return nil
}

func provider(a account) string {
	switch {
	case a.Claude || a.Upstream == "claude":
		return "claude"
	case a.Grok || a.Upstream == "grok":
		return "grok"
	case a.Antigravity || a.Upstream == "antigravity":
		return "antigravity"
	case a.Kiro || a.Upstream == "kiro":
		return "kiro"
	case a.Responses || a.Upstream == "openai_responses":
		return "openai-responses"
	default:
		return "codex"
	}
}

func (h *Host) Sources(ctx context.Context) ([]detector.Source, error) {
	var v struct {
		Accounts []account `json:"accounts"`
	}
	if err := h.admin(ctx, "/api/admin/accounts", &v); err != nil {
		return nil, err
	}
	out := make([]detector.Source, 0, len(v.Accounts))
	for _, a := range v.Accounts {
		if a.ID <= 0 {
			continue
		}
		id := strconv.FormatInt(a.ID, 10)
		name := a.Name
		if name == "" {
			name = a.Email
		}
		if name == "" {
			name = "账号 #" + id
		}
		kind := "oauth"
		if a.Type == "api" || a.Responses || a.Grok || a.Kiro || a.Antigravity {
			kind = "api"
		}
		out = append(out, detector.Source{ID: id, Index: id, Name: name, Provider: provider(a), Kind: kind, Disabled: !a.Enabled || a.Locked, Status: a.Status})
	}
	return out, nil
}

func validID(id string) bool {
	n, err := strconv.ParseInt(id, 10, 64)
	return err == nil && n > 0 && strconv.FormatInt(n, 10) == id
}

func (h *Host) Models(ctx context.Context, s detector.Source) ([]detector.Model, error) {
	if !validID(s.ID) {
		return nil, errors.New("账号 ID 无效")
	}
	var v struct {
		Models []string `json:"models"`
	}
	if err := h.admin(ctx, "/api/admin/accounts/"+s.ID+"/quality-test/options", &v); err != nil {
		return nil, err
	}
	out := make([]detector.Model, 0, len(v.Models))
	seen := map[string]bool{}
	for _, m := range v.Models {
		if m == "" || seen[m] {
			continue
		}
		seen[m] = true
		out = append(out, detector.Model{ID: m, Evidence: "codex2api.account_catalog"})
	}
	return out, nil
}

// Ordinary keys ignore the pin header. Recheck our exact key before every
// execution and require the server's matching account echo on every response.
func (h *Host) verifyKey(ctx context.Context) error {
	var v struct {
		Keys []struct {
			ID      int64  `json:"id"`
			Key     string `json:"raw_key"`
			Enabled bool   `json:"enabled"`
			Limits  struct {
				External bool `json:"external_scheduler"`
			} `json:"limits"`
		} `json:"keys"`
	}
	if err := h.admin(ctx, "/api/admin/keys", &v); err != nil {
		return err
	}
	for _, k := range v.Keys {
		if k.ID == h.config.ExecutionKeyID && k.Enabled && k.Limits.External && subtle.ConstantTimeCompare([]byte(k.Key), []byte(h.config.ExecutionKey)) == 1 {
			return nil
		}
	}
	return errors.New("专用测试 Key 不可用或已关闭固定账号模式，未发送模型请求")
}

func (h *Host) Execute(ctx context.Context, c detector.Call) (reply detector.Reply, err error) {
	if c.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, c.Timeout)
		defer cancel()
	}
	if !validID(c.Source.ID) {
		return reply, errors.New("账号 ID 无效")
	}
	sources, err := h.Sources(ctx)
	if err != nil {
		return reply, err
	}
	found := false
	for _, s := range sources {
		if s.ID == c.Source.ID && !s.Disabled && s.Provider == c.Source.Provider {
			found = true
		}
	}
	if !found {
		return reply, errors.New("固定账号已禁用、消失或类型改变；没有切换账号")
	}
	models, err := h.Models(ctx, c.Source)
	if err != nil {
		return reply, err
	}
	found = false
	for _, m := range models {
		if m.ID == c.Model {
			found = true
		}
	}
	if !found {
		return reply, errors.New("所选模型已不在该账号目录，未切换模型或账号")
	}
	if err = h.verifyKey(ctx); err != nil {
		return reply, err
	}
	protocol := c.Protocol
	if protocol == "" {
		protocol = "responses"
		if c.Source.Provider == "claude" {
			protocol = "messages"
		}
	}
	built, err := lmfpd.BuildRequest(lmfpd.DetectConfig{BaseURL: h.config.BaseURL + "/v1", APIKey: h.config.ExecutionKey, Model: c.Model, API: lmfpd.API(protocol), Effort: c.Effort}, c.Prompt)
	if err != nil {
		return reply, errors.New("模型请求参数不支持")
	}
	built.Body["tools"] = []any{}
	if protocol == "responses" {
		built.Body["store"] = false
	}
	payload, err := json.Marshal(built.Body)
	if err != nil {
		return reply, errors.New("模型请求编码失败")
	}
	path := map[string]string{"responses": "/v1/responses", "chat_completions": "/v1/chat/completions", "messages": "/v1/messages"}[protocol]
	if path == "" {
		return reply, errors.New("请求协议不支持")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, h.config.BaseURL+path, bytes.NewReader(payload))
	if err != nil {
		return reply, errors.New("无法建立模型请求")
	}
	req.Header.Set("Authorization", "Bearer "+h.config.ExecutionKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set(PinHeader, c.Source.ID)
	req.Header.Set("Session_id", c.Session)
	req.Header.Set("X-Session-Id", c.Session)
	started := time.Now()
	resp, err := h.client.Do(req)
	if err != nil {
		return reply, errors.New("固定账号请求中断或超时；未重试或回退")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return reply, fmt.Errorf("固定账号返回 HTTP %d；未切换账号", resp.StatusCode)
	}
	if resp.Header.Get(PinHeader) != c.Source.ID {
		return reply, errors.New("codex2api 未回显匹配的固定账号 ID，结果不参与归因")
	}
	reply, err = host.ReadHTTPStream(resp.Body, started)
	reply.PinnedAuthID = c.Source.ID
	for _, secret := range []string{h.config.AdminKey, h.config.ExecutionKey} {
		reply.Text = strings.ReplaceAll(reply.Text, secret, "[REDACTED]")
		reply.ProtocolDiagnostic = strings.ReplaceAll(reply.ProtocolDiagnostic, secret, "[REDACTED]")
	}
	if err != nil {
		return reply, errors.New("固定账号回答未正常完成、连接中断或响应格式错误；保留已收到内容，不参与归因")
	}
	return reply, nil
}
