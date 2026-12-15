//go:build windows

package services

import (
	"context"

	"cloudflared-client/internal/cloudns"
)

type CloudDNSAccountView struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	AuthID  string `json:"authId"`
	Created string `json:"created"`
}

type CloudDNSRecord struct {
	ID     string `json:"id"`
	Host   string `json:"host"`
	Type   string `json:"type"`
	Target string `json:"target"`
	TTL    int    `json:"ttl"`
	Status string `json:"status"`
}

type CloudDNSService struct {
	Store *cloudns.Store
}

func (s *CloudDNSService) ListAccounts() ([]CloudDNSAccountView, error) {
	list, err := s.Store.List()
	if err != nil {
		return nil, err
	}
	out := make([]CloudDNSAccountView, 0, len(list))
	for _, a := range list {
		out = append(out, CloudDNSAccountView{ID: a.ID, Name: a.Name, AuthID: a.AuthID, Created: a.CreatedAt.Format("2006-01-02 15:04")})
	}
	return out, nil
}

func (s *CloudDNSService) SaveAccount(name, authID, password string) error {
	_, err := s.Store.Save(name, authID, password)
	return err
}

func (s *CloudDNSService) ListZones(accountID string) ([]string, error) {
	authID, password, err := s.Store.Credentials(accountID)
	if err != nil {
		return nil, err
	}
	return (cloudns.Client{}).ListZones(context.Background(), authID, password)
}

func (s *CloudDNSService) ListRecords(accountID, zone string) ([]CloudDNSRecord, error) {
	authID, password, err := s.Store.Credentials(accountID)
	if err != nil {
		return nil, err
	}
	records, err := (cloudns.Client{}).ListRecords(context.Background(), authID, password, zone)
	if err != nil {
		return nil, err
	}
	out := make([]CloudDNSRecord, 0, len(records))
	for _, r := range records {
		out = append(out, CloudDNSRecord{ID: r.ID, Host: r.Host, Type: r.Type, Target: r.Target, TTL: r.TTL, Status: r.Status})
	}
	return out, nil
}

func (s *CloudDNSService) AddCNAME(accountID, zone, host, target string, ttl int) error {
	authID, password, err := s.Store.Credentials(accountID)
	if err != nil {
		return err
	}
	return (cloudns.Client{}).AddCNAME(context.Background(), authID, password, zone, host, target, ttl)
}

func (s *CloudDNSService) DeleteRecord(accountID, zone, recordID string) error {
	authID, password, err := s.Store.Credentials(accountID)
	if err != nil {
		return err
	}
	return (cloudns.Client{}).DeleteRecord(context.Background(), authID, password, zone, recordID)
}