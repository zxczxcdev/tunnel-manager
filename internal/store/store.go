package store

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"tunnel-manager/internal/winproc"
)

const DefaultDaemonPort = 7788

type SavedProject struct {
	ID             string            `json:"id"`
	Name           string            `json:"name"`
	WorkingDir     string            `json:"workingDir"`
	Command        string            `json:"command"`
	Port           int               `json:"port"`
	AutoTunnel     string            `json:"autoTunnel"` // "none" | "quick" | "zerotrust"
	TunnelHostname string            `json:"tunnelHostname,omitempty"`
	TunnelPath     string            `json:"tunnelPath,omitempty"`
	Env            map[string]string `json:"env,omitempty"`
	CreatedAt      time.Time         `json:"createdAt"`
}

type CloudflareSettings struct {
	EncryptedAPIToken string `json:"encryptedApiToken,omitempty"`
	AccountID         string `json:"accountId,omitempty"`
	AccountName       string `json:"accountName,omitempty"`
	TunnelID          string `json:"tunnelId,omitempty"`
	TunnelName        string `json:"tunnelName,omitempty"`
	DefaultZone       string `json:"defaultZone,omitempty"`
}

type TelegramSettings struct {
	Enabled              bool   `json:"enabled"`
	EncryptedBotToken    string `json:"encryptedBotToken,omitempty"`
	ChatID               string `json:"chatId,omitempty"`
	AlertOnPortConflict  bool   `json:"alertOnPortConflict"`
	AlertOnOfflineOrigin bool   `json:"alertOnOfflineOrigin"`
	AlertOnRecovery      bool   `json:"alertOnRecovery"`
}

type AppConfig struct {
	DaemonPort int                `json:"daemonPort"`
	Cloudflare CloudflareSettings `json:"cloudflare"`
	Telegram   TelegramSettings   `json:"telegram"`
	Projects   []SavedProject     `json:"projects"`
}

type Store struct {
	mu      sync.RWMutex
	baseDir string
	cfgPath string
	cfg     AppConfig
}

func DefaultBaseDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".tunnel-manager"), nil
}

func NewStore(baseDir string) (*Store, error) {
	if baseDir == "" {
		var err error
		baseDir, err = DefaultBaseDir()
		if err != nil {
			return nil, err
		}
	}
	if err := os.MkdirAll(filepath.Join(baseDir, "logs"), 0o700); err != nil {
		return nil, err
	}
	s := &Store{
		baseDir: baseDir,
		cfgPath: filepath.Join(baseDir, "config.json"),
		cfg: AppConfig{
			DaemonPort: DefaultDaemonPort,
			Telegram: TelegramSettings{
				AlertOnPortConflict:  true,
				AlertOnOfflineOrigin: true,
				AlertOnRecovery:      true,
			},
			Projects: []SavedProject{},
		},
	}
	_ = s.load()
	return s, nil
}

func (s *Store) BaseDir() string {
	return s.baseDir
}

func (s *Store) LogsDir() string {
	return filepath.Join(s.baseDir, "logs")
}

func (s *Store) load() error {
	raw, err := os.ReadFile(s.cfgPath)
	if err != nil {
		return err
	}
	loaded := AppConfig{
		DaemonPort: DefaultDaemonPort,
		Telegram: TelegramSettings{
			AlertOnPortConflict:  true,
			AlertOnOfflineOrigin: true,
			AlertOnRecovery:      true,
		},
	}
	if err := json.Unmarshal(raw, &loaded); err != nil {
		return err
	}
	if loaded.DaemonPort <= 0 {
		loaded.DaemonPort = DefaultDaemonPort
	}
	if loaded.Projects == nil {
		loaded.Projects = []SavedProject{}
	}
	s.cfg = loaded
	return nil
}

func (s *Store) saveLocked() error {
	data, err := json.MarshalIndent(s.cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.cfgPath + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.cfgPath)
}

func (s *Store) GetConfig() AppConfig {
	s.mu.RLock()
	defer s.mu.RUnlock()
	cp := s.cfg
	cp.Projects = make([]SavedProject, len(s.cfg.Projects))
	copy(cp.Projects, s.cfg.Projects)
	return cp
}

func (s *Store) HasAPIToken() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return strings.TrimSpace(s.cfg.Cloudflare.EncryptedAPIToken) != ""
}

func (s *Store) GetAPIToken() (string, error) {
	s.mu.RLock()
	enc := s.cfg.Cloudflare.EncryptedAPIToken
	s.mu.RUnlock()
	if strings.TrimSpace(enc) == "" {
		return "", nil
	}
	return winproc.UnprotectSecret(enc)
}

type UpdateCloudflareInput struct {
	APIToken    *string
	AccountID   string
	AccountName string
	TunnelID    string
	TunnelName  string
	DefaultZone string
}

func (s *Store) UpdateCloudflare(in UpdateCloudflareInput) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if in.APIToken != nil {
		trimmed := strings.TrimSpace(*in.APIToken)
		if trimmed == "" {
			s.cfg.Cloudflare.EncryptedAPIToken = ""
		} else {
			enc, err := winproc.ProtectSecret(trimmed)
			if err != nil {
				return err
			}
			s.cfg.Cloudflare.EncryptedAPIToken = enc
		}
	}
	if in.AccountID != "" || (in.APIToken != nil && *in.APIToken == "") {
		s.cfg.Cloudflare.AccountID = strings.TrimSpace(in.AccountID)
	}
	if in.AccountName != "" || (in.APIToken != nil && *in.APIToken == "") {
		s.cfg.Cloudflare.AccountName = strings.TrimSpace(in.AccountName)
	}
	if in.TunnelID != "" || (in.APIToken != nil && *in.APIToken == "") {
		s.cfg.Cloudflare.TunnelID = strings.TrimSpace(in.TunnelID)
	}
	if in.TunnelName != "" || (in.APIToken != nil && *in.APIToken == "") {
		s.cfg.Cloudflare.TunnelName = strings.TrimSpace(in.TunnelName)
	}
	s.cfg.Cloudflare.DefaultZone = strings.TrimSpace(in.DefaultZone)
	return s.saveLocked()
}

func (s *Store) HasTelegramBotToken() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return strings.TrimSpace(s.cfg.Telegram.EncryptedBotToken) != ""
}

func (s *Store) GetTelegramBotToken() (string, error) {
	s.mu.RLock()
	enc := s.cfg.Telegram.EncryptedBotToken
	s.mu.RUnlock()
	if strings.TrimSpace(enc) == "" {
		return "", nil
	}
	return winproc.UnprotectSecret(enc)
}

type UpdateTelegramInput struct {
	Enabled              bool
	BotToken             *string
	ChatID               string
	AlertOnPortConflict  bool
	AlertOnOfflineOrigin bool
	AlertOnRecovery      bool
}

func (s *Store) UpdateTelegram(in UpdateTelegramInput) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.cfg.Telegram.Enabled = in.Enabled
	if in.BotToken != nil {
		trimmed := strings.TrimSpace(*in.BotToken)
		if trimmed == "" {
			s.cfg.Telegram.EncryptedBotToken = ""
		} else {
			enc, err := winproc.ProtectSecret(trimmed)
			if err != nil {
				return err
			}
			s.cfg.Telegram.EncryptedBotToken = enc
		}
	}
	s.cfg.Telegram.ChatID = strings.TrimSpace(in.ChatID)
	s.cfg.Telegram.AlertOnPortConflict = in.AlertOnPortConflict
	s.cfg.Telegram.AlertOnOfflineOrigin = in.AlertOnOfflineOrigin
	s.cfg.Telegram.AlertOnRecovery = in.AlertOnRecovery
	return s.saveLocked()
}

func (s *Store) UpsertProject(p SavedProject) (SavedProject, error) {
	p.Name = strings.TrimSpace(p.Name)
	p.WorkingDir = filepath.Clean(strings.TrimSpace(p.WorkingDir))
	p.Command = strings.TrimSpace(p.Command)
	if p.Name == "" {
		return p, fmt.Errorf("tên dự án không được để trống")
	}
	if p.WorkingDir == "" || p.WorkingDir == "." {
		return p, fmt.Errorf("thư mục dự án không hợp lệ")
	}
	if p.AutoTunnel == "" {
		p.AutoTunnel = "none"
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if p.ID == "" {
		// Check if same workingDir + port already exists to update cleanly.
		for idx, existing := range s.cfg.Projects {
			if strings.EqualFold(existing.WorkingDir, p.WorkingDir) && existing.Port == p.Port {
				p.ID = existing.ID
				p.CreatedAt = existing.CreatedAt
				s.cfg.Projects[idx] = p
				return p, s.saveLocked()
			}
		}
		p.ID = newShortID()
		p.CreatedAt = time.Now()
		s.cfg.Projects = append(s.cfg.Projects, p)
		return p, s.saveLocked()
	}

	for idx, existing := range s.cfg.Projects {
		if existing.ID == p.ID {
			if p.CreatedAt.IsZero() {
				p.CreatedAt = existing.CreatedAt
			}
			s.cfg.Projects[idx] = p
			return p, s.saveLocked()
		}
	}
	if p.CreatedAt.IsZero() {
		p.CreatedAt = time.Now()
	}
	s.cfg.Projects = append(s.cfg.Projects, p)
	return p, s.saveLocked()
}

func (s *Store) GetProject(idOrName string) (SavedProject, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	target := strings.TrimSpace(idOrName)
	for _, p := range s.cfg.Projects {
		if p.ID == target || strings.EqualFold(p.Name, target) {
			return p, true
		}
	}
	return SavedProject{}, false
}

func (s *Store) DeleteProject(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	filtered := make([]SavedProject, 0, len(s.cfg.Projects))
	found := false
	for _, p := range s.cfg.Projects {
		if p.ID == id || strings.EqualFold(p.Name, id) {
			found = true
			continue
		}
		filtered = append(filtered, p)
	}
	if !found {
		return fmt.Errorf("không tìm thấy dự án %q", id)
	}
	s.cfg.Projects = filtered
	return s.saveLocked()
}

func newShortID() string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return "prj-" + hex.EncodeToString(b[:])
}
