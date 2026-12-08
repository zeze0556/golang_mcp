package sshmcp

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"net"
	"testing"

	"golang.org/x/crypto/ssh"
)

// callbackAllows 调用回调判定是否放行该主机密钥。
func callbackAllows(cb ssh.HostKeyCallback, key ssh.PublicKey) bool {
	addr := &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 22}
	return cb("testhost:22", addr, key) == nil
}

// TestHostKeyCallbackInsecure 验证 buildHostKeyCallback 在两种模式下的行为边界。
func TestHostKeyCallbackInsecure(t *testing.T) {
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	missing := "/nonexistent/known_hosts_for_test"

	// insecure=true：无论 known_hosts 是否存在都应放行
	if !callbackAllows(buildHostKeyCallback(missing, true), key) {
		t.Fatal("insecure=true should allow any host key")
	}
	// insecure=false 且文件不存在：必须 fail-closed
	if callbackAllows(buildHostKeyCallback(missing, false), key) {
		t.Fatal("insecure=false with missing known_hosts should reject")
	}
}

// TestHostKeyCallbackPriorityViaGetClient 验证三态优先级：
// server 显式配置（含 false）> 全局开关 > 默认严格。
// 通过 GetClient 取回真实 client.config.HostKeyCallback 并探测其行为。
func TestHostKeyCallbackPriorityViaGetClient(t *testing.T) {
	// 动态生成签名者，导出为 PEM 作为 KeyContent，保证 GetClient 能真实解析。
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	pemBlock := &pem.Block{Type: "PRIVATE KEY", Bytes: der}
	keyContent := string(pem.EncodeToMemory(pemBlock))

	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	hostKey, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}

	makeCfg := func(global bool, server *bool) Config {
		return Config{
			InsecureIgnoreHostKey: global,
			KnownHostsPath:        "/nonexistent/known_hosts_for_test",
			Servers: map[string]SSHConfig{
				"s": {
					Host:                  "127.0.0.1",
					Port:                  22,
					User:                  "root",
					KeyContent:            keyContent,
					InsecureIgnoreHostKey: server,
				},
			},
		}
	}
	boolPtr := func(b bool) *bool { return &b }

	cases := []struct {
		name         string
		global       bool
		server       *bool
		wantInsecure bool
	}{
		{"全局false-server未配置-继承严格", false, nil, false},
		{"全局true-server未配置-继承跳过", true, nil, true},
		{"全局true-server显式false-覆盖为严格", true, boolPtr(false), false},
		{"全局false-server显式true-覆盖为跳过", false, boolPtr(true), true},
		{"全局true-server显式true-跳过", true, boolPtr(true), true},
		{"全局false-server显式false-严格", false, boolPtr(false), false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sm := NewServerManager(makeCfg(tc.global, tc.server), "")
			client, err := sm.GetClient("s")
			if err != nil {
				t.Fatalf("GetClient: %v", err)
			}
			got := callbackAllows(client.config.HostKeyCallback, hostKey)
			if got != tc.wantInsecure {
				t.Fatalf("global=%v server=%v => insecure=%v, want %v",
					tc.global, tc.server, got, tc.wantInsecure)
			}
		})
	}
}
