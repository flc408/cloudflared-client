package cfd

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

type Rule struct {
	Hostname string `yaml:"hostname,omitempty" json:"hostname"`
	Path     string `yaml:"path,omitempty" json:"path"`
	Service  string `yaml:"service" json:"service"`
}

type Config struct {
	Tunnel          string `yaml:"tunnel" json:"tunnel"`
	CredentialsFile string `yaml:"credentials-file" json:"credentialsFile"`
	Ingress         []Rule `yaml:"ingress" json:"ingress"`
}

func LoadConfig(path string) (Config, error) {
	var c Config
	b, err := os.ReadFile(path)
	if err != nil {
		return c, err
	}
	err = yaml.Unmarshal(b, &c)
	return c, err
}

func SaveConfig(path string, c Config) error {
	b, err := marshalConfig(path, c)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".config-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	remove := true
	defer func() {
		if remove {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(b); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	remove = false
	return nil
}

func marshalConfig(path string, c Config) ([]byte, error) {
	existing, err := os.ReadFile(path)
	switch {
	case err == nil && len(bytes.TrimSpace(existing)) > 0:
		merged, mergeErr := mergeConfigYAML(existing, c)
		if mergeErr != nil {
			return nil, fmt.Errorf("现有 config.yml 无法解析，未覆盖原文件：%w", mergeErr)
		}
		return merged, nil
	case err == nil, errors.Is(err, os.ErrNotExist):
		return yaml.Marshal(c)
	default:
		return nil, err
	}
}

func mergeConfigYAML(existing []byte, c Config) ([]byte, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(existing, &doc); err != nil {
		return nil, err
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, errors.New("根节点必须是映射")
	}
	root := doc.Content[0]
	oldRules := map[string][]*yaml.Node{}
	if old := mappingValue(root, "ingress"); old != nil && old.Kind == yaml.SequenceNode {
		for _, item := range old.Content {
			if item.Kind != yaml.MappingNode {
				continue
			}
			key := ruleKey(scalarValue(item, "hostname"), scalarValue(item, "path"))
			oldRules[key] = append(oldRules[key], item)
		}
	}
	setMappingString(root, "tunnel", c.Tunnel)
	setMappingString(root, "credentials-file", c.CredentialsFile)
	seq := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
	for _, r := range c.Ingress {
		key := ruleKey(r.Hostname, r.Path)
		var node *yaml.Node
		if list := oldRules[key]; len(list) > 0 {
			node = cloneYAMLNode(list[0])
			oldRules[key] = list[1:]
		} else {
			var err error
			node, err = yamlRuleNode(r)
			if err != nil {
				return nil, err
			}
		}
		setRuleNode(node, r)
		seq.Content = append(seq.Content, node)
	}
	setMappingValue(root, "ingress", seq)
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(&doc); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func ruleKey(hostname, path string) string {
	hostname = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(hostname)), ".")
	return hostname + "\x00" + strings.TrimSpace(path)
}

func mappingValue(m *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1]
		}
	}
	return nil
}

func scalarValue(m *yaml.Node, key string) string {
	v := mappingValue(m, key)
	if v == nil || v.Kind != yaml.ScalarNode {
		return ""
	}
	return v.Value
}

func setMappingString(m *yaml.Node, key, value string) {
	v := mappingValue(m, key)
	if v == nil {
		setMappingValue(m, key, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value})
		return
	}
	*v = yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value}
}

func setMappingValue(m *yaml.Node, key string, value *yaml.Node) {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			m.Content[i+1] = value
			return
		}
	}
	m.Content = append(m.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key},
		value,
	)
}

func removeMappingKey(m *yaml.Node, key string) {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			m.Content = append(m.Content[:i], m.Content[i+2:]...)
			return
		}
	}
}

func yamlRuleNode(r Rule) (*yaml.Node, error) {
	b, err := yaml.Marshal(r)
	if err != nil {
		return nil, err
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(b, &doc); err != nil {
		return nil, err
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, errors.New("规则无法序列化")
	}
	return doc.Content[0], nil
}

func setRuleNode(node *yaml.Node, r Rule) {
	if r.Hostname == "" {
		removeMappingKey(node, "hostname")
	} else {
		setMappingString(node, "hostname", r.Hostname)
	}
	if r.Path == "" {
		removeMappingKey(node, "path")
	} else {
		setMappingString(node, "path", r.Path)
	}
	setMappingString(node, "service", r.Service)
}

func cloneYAMLNode(n *yaml.Node) *yaml.Node {
	if n == nil {
		return nil
	}
	c := *n
	c.Content = make([]*yaml.Node, len(n.Content))
	for i, child := range n.Content {
		c.Content[i] = cloneYAMLNode(child)
	}
	return &c
}

func (c Client) ValidateIngress(ctx context.Context, configPath string) error {
	args := []string{"tunnel", "--config", configPath, "ingress", "validate"}
	res, err := c.R.Run(ctx, c.Exe, args, nil)
	if err != nil {
		return err
	}
	if res.ExitCode != 0 {
		return &CommandError{Args: args, ExitCode: res.ExitCode, Stderr: res.Stderr}
	}
	return nil
}
