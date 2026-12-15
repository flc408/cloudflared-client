//go:build windows

package frpstore

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"cloudflared-client/internal/secret"
)

type Server struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Addr      string    `json:"addr"`
	Port      int       `json:"port"`
	TokenEnc  string    `json:"tokenEnc"`
	CreatedAt time.Time `json:"createdAt"`
}

type Proxy struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	ServerID     string    `json:"serverId"`
	Type         string    `json:"type"`
	LocalIP      string    `json:"localIp"`
	LocalPort    int       `json:"localPort"`
	RemotePort   int       `json:"remotePort"`
	CustomDomain string    `json:"customDomain"`
	CreatedAt    time.Time `json:"createdAt"`
}

type dataFile struct {
	Servers []Server `json:"servers"`
	Proxies []Proxy  `json:"proxies"`
}

type Store struct {
	DataDir string
}

func (s *Store) path() string {
	return filepath.Join(s.DataDir, "frp.json")
}

func (s *Store) load() (dataFile, error) {
	var f dataFile
	b, err := os.ReadFile(s.path())
	if errors.Is(err, os.ErrNotExist) {
		return dataFile{}, nil
	}
	if err != nil {
		return f, err
	}
	err = json.Unmarshal(b, &f)
	return f, err
}

func (s *Store) save(f dataFile) error {
	if err := os.MkdirAll(s.DataDir, 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path())
}

func (s *Store) ListServers() ([]Server, error) {
	f, err := s.load()
	return f.Servers, err
}

func (s *Store) ListProxies() ([]Proxy, error) {
	f, err := s.load()
	return f.Proxies, err
}

func (s *Store) SaveServer(id, name, addr string, port int, token string) (Server, error) {
	if addr == "" || port <= 0 {
		return Server{}, errors.New("服务器地址和端口不能为空")
	}
	if name == "" {
		name = addr
	}
	f, err := s.load()
	if err != nil {
		return Server{}, err
	}
	for i := range f.Servers {
		if f.Servers[i].ID != id {
			continue
		}
		f.Servers[i].Name = name
		f.Servers[i].Addr = addr
		f.Servers[i].Port = port
		if token != "" {
			enc, err := secret.Protect([]byte(token))
			if err != nil {
				return Server{}, err
			}
			f.Servers[i].TokenEnc = base64.StdEncoding.EncodeToString(enc)
		}
		if err := s.save(f); err != nil {
			return Server{}, err
		}
		return f.Servers[i], nil
	}
	enc, err := secret.Protect([]byte(token))
	if err != nil {
		return Server{}, err
	}
	srv := Server{
		ID:        newID(),
		Name:      name,
		Addr:      addr,
		Port:      port,
		TokenEnc:  base64.StdEncoding.EncodeToString(enc),
		CreatedAt: time.Now(),
	}
	f.Servers = append(f.Servers, srv)
	return srv, s.save(f)
}

func (s *Store) DeleteServer(id string) error {
	f, err := s.load()
	if err != nil {
		return err
	}
	for _, p := range f.Proxies {
		if p.ServerID == id {
			return errors.New("该服务器下还有映射，请先删除映射")
		}
	}
	out := f.Servers[:0]
	for _, srv := range f.Servers {
		if srv.ID != id {
			out = append(out, srv)
		}
	}
	f.Servers = out
	return s.save(f)
}

func (s *Store) SaveProxy(p Proxy) (Proxy, error) {
	if p.Name == "" {
		return Proxy{}, errors.New("映射名称不能为空")
	}
	if p.ServerID == "" {
		return Proxy{}, errors.New("请选择服务器")
	}
	if p.Type == "" {
		p.Type = "tcp"
	}
	if p.LocalIP == "" {
		p.LocalIP = "127.0.0.1"
	}
	if p.LocalPort <= 0 {
		return Proxy{}, errors.New("本地端口不能为空")
	}
	if p.Type == "tcp" && p.RemotePort <= 0 {
		return Proxy{}, errors.New("TCP 映射需要填写远程端口")
	}
	if (p.Type == "http" || p.Type == "https") && p.CustomDomain == "" {
		return Proxy{}, errors.New("HTTP/HTTPS 映射需要填写自定义域名")
	}
	f, err := s.load()
	if err != nil {
		return Proxy{}, err
	}
	if p.ID != "" {
		for i := range f.Proxies {
			if f.Proxies[i].ID == p.ID {
				p.CreatedAt = f.Proxies[i].CreatedAt
				f.Proxies[i] = p
				return p, s.save(f)
			}
		}
	}
	p.ID = newID()
	p.CreatedAt = time.Now()
	f.Proxies = append(f.Proxies, p)
	return p, s.save(f)
}

func (s *Store) DeleteProxy(id string) error {
	f, err := s.load()
	if err != nil {
		return err
	}
	out := f.Proxies[:0]
	for _, p := range f.Proxies {
		if p.ID != id {
			out = append(out, p)
		}
	}
	f.Proxies = out
	return s.save(f)
}

func (s *Store) ServerCredentials(id string) (Server, string, error) {
	f, err := s.load()
	if err != nil {
		return Server{}, "", err
	}
	for _, srv := range f.Servers {
		if srv.ID != id {
			continue
		}
		if srv.TokenEnc == "" {
			return srv, "", nil
		}
		enc, err := base64.StdEncoding.DecodeString(srv.TokenEnc)
		if err != nil {
			return srv, "", errors.New("FRP Token 数据损坏")
		}
		plain, err := secret.Unprotect(enc)
		if err != nil {
			return srv, "", errors.New("FRP Token 解密失败，请重新保存服务器")
		}
		return srv, string(plain), nil
	}
	return Server{}, "", errors.New("FRP 服务器不存在")
}

func (s *Store) ProxyByID(id string) (Proxy, error) {
	f, err := s.load()
	if err != nil {
		return Proxy{}, err
	}
	for _, p := range f.Proxies {
		if p.ID == id {
			return p, nil
		}
	}
	return Proxy{}, errors.New("FRP 映射不存在")
}

func newID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return time.Now().Format("20060102150405")
	}
	return hex.EncodeToString(b[:])
}