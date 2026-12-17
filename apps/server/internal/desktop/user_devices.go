package desktop

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// 用户自建 runtime 设备（本机/SSH 服务器）：令牌落盘在 agents/host/{user}，Bearer 连 /ws/device。
// 点「添加」只签发安装票（ticket），不写终端、不占 deviceId；runtime 首次登记后再落 rt-* 设备。
const (
	userDevicesFileName = "runtime-devices.json"
	deviceTokenBytes    = 24
	enrollIDPrefix      = "enroll-"
)

var (
	errUserDeviceNotFound = errors.New("runtime device not found")
	errInvalidClaimedID   = errors.New("claimed deviceId must be rt- + 16 hex")
	runtimeComputedIDRe   = regexp.MustCompile(`^rt-[0-9a-f]{16}$`)
)

// UserDeviceRecord 已绑定的无头 runtime 设备凭据（DeviceID 为 rt-*）。
// 安装票（未 claim）也用本结构返回 API：DeviceID 为空，仅 Token + 元数据。
type UserDeviceRecord struct {
	DeviceID  string    `json:"deviceId"`
	Token     string    `json:"token"`
	Label     string    `json:"label"`
	OSHint    string    `json:"osHint,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
	// SSH 元数据仅展示用；安装命令用户在目标机自行执行，不代存密钥。
	SSHHost string `json:"sshHost,omitempty"`
	SSHPort int    `json:"sshPort,omitempty"`
	SSHUser string `json:"sshUser,omitempty"`
	// PendingUninstall 离线解绑：列表已删，令牌暂留；再次上线推自卸载后吊销。不上线则一直挂着不算。
	PendingUninstall bool `json:"pendingUninstall,omitempty"`
	// ManagedByPlatform 平台宿主（如内置 Linux 容器）管理的设备；解绑时一并拆除容器。
	ManagedByPlatform bool `json:"managedByPlatform,omitempty"`
	// PlatformFlavor 平台云桌面品类（ubuntu / kylin）；每种各 1 台。
	PlatformFlavor string `json:"platformFlavor,omitempty"`
}

// installTicket 未 claim 的安装令牌：点 + 只换这一张票，不进终端列表。
type installTicket struct {
	Token             string    `json:"token"`
	Label             string    `json:"label"`
	OSHint            string    `json:"osHint,omitempty"`
	CreatedAt         time.Time `json:"createdAt"`
	SSHHost           string    `json:"sshHost,omitempty"`
	SSHPort           int       `json:"sshPort,omitempty"`
	SSHUser           string    `json:"sshUser,omitempty"`
	ManagedByPlatform bool      `json:"managedByPlatform,omitempty"`
	PlatformFlavor    string    `json:"platformFlavor,omitempty"`
}

type userDevicesFile struct {
	Devices []UserDeviceRecord `json:"devices"`
	Tickets []installTicket    `json:"tickets,omitempty"`
}

// userDeviceStore 按用户持久化 runtime 设备令牌与安装票。
type userDeviceStore struct {
	agentsRoot string
	mu         sync.Mutex
}

func newUserDeviceStore(agentsRoot string) *userDeviceStore {
	return &userDeviceStore{agentsRoot: strings.TrimSpace(agentsRoot)}
}

func ticketFromLegacyEnroll(row UserDeviceRecord) installTicket {
	return installTicket{
		Token:             row.Token,
		Label:             row.Label,
		OSHint:            row.OSHint,
		CreatedAt:         row.CreatedAt,
		SSHHost:           row.SSHHost,
		SSHPort:           row.SSHPort,
		SSHUser:           row.SSHUser,
		ManagedByPlatform: row.ManagedByPlatform,
		PlatformFlavor:    row.PlatformFlavor,
	}
}

func recordFromTicket(t installTicket) UserDeviceRecord {
	return UserDeviceRecord{
		Token:             t.Token,
		Label:             t.Label,
		OSHint:            t.OSHint,
		CreatedAt:         t.CreatedAt,
		SSHHost:           t.SSHHost,
		SSHPort:           t.SSHPort,
		SSHUser:           t.SSHUser,
		ManagedByPlatform: t.ManagedByPlatform,
		PlatformFlavor:    t.PlatformFlavor,
	}
}

func platformDeviceMatchesFlavor(managed bool, osHint, flavor, want string) bool {
	if !managed || !strings.EqualFold(osHint, "linux") {
		return false
	}
	return NormalizePlatformFlavor(flavor) == NormalizePlatformFlavor(want)
}

func (s *userDeviceStore) loadAll(userID string) ([]UserDeviceRecord, []installTicket, error) {
	raw, err := ReadStateFile(s.agentsRoot, userID, userDevicesFileName)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil, nil
		}
		return nil, nil, err
	}
	var file userDevicesFile
	if err := json.Unmarshal(raw, &file); err != nil {
		return nil, nil, err
	}
	devices := make([]UserDeviceRecord, 0, len(file.Devices))
	tickets := make([]installTicket, 0, len(file.Tickets)+len(file.Devices))
	for _, row := range file.Devices {
		id := strings.TrimSpace(row.DeviceID)
		tok := strings.TrimSpace(row.Token)
		if tok == "" {
			continue
		}
		row.DeviceID = id
		row.Token = tok
		row.Label = strings.TrimSpace(row.Label)
		row.OSHint = strings.TrimSpace(row.OSHint)
		row.SSHHost = strings.TrimSpace(row.SSHHost)
		row.SSHUser = strings.TrimSpace(row.SSHUser)
		// 旧版 enroll-* 行升为安装票，不再占设备位。
		if IsEnrollDeviceID(id) || id == "" {
			tickets = append(tickets, ticketFromLegacyEnroll(row))
			continue
		}
		devices = append(devices, row)
	}
	for _, t := range file.Tickets {
		tok := strings.TrimSpace(t.Token)
		if tok == "" {
			continue
		}
		t.Token = tok
		t.Label = strings.TrimSpace(t.Label)
		t.OSHint = strings.TrimSpace(t.OSHint)
		t.SSHHost = strings.TrimSpace(t.SSHHost)
		t.SSHUser = strings.TrimSpace(t.SSHUser)
		tickets = append(tickets, t)
	}
	return devices, tickets, nil
}

func (s *userDeviceStore) saveAll(userID string, devices []UserDeviceRecord, tickets []installTicket) error {
	raw, err := json.MarshalIndent(userDevicesFile{Devices: devices, Tickets: tickets}, "", "  ")
	if err != nil {
		return err
	}
	return WriteStateFile(s.agentsRoot, userID, userDevicesFileName, raw, 0o600)
}

func newDeviceToken() (string, error) {
	var b [deviceTokenBytes]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

// IsEnrollDeviceID 是否为旧版待安装临时键（列表与落盘均已弃用，仅兼容清理）。
func IsEnrollDeviceID(id string) bool {
	return strings.HasPrefix(strings.TrimSpace(id), enrollIDPrefix)
}

// RuntimeDeviceIDFromMachineKey 与 runtime 一致：rt- + sha256(trim(raw)) 前 16 hex。
func RuntimeDeviceIDFromMachineKey(raw string) string {
	key := strings.TrimSpace(raw)
	sum := sha256.Sum256([]byte(key))
	return fmt.Sprintf("rt-%x", sum[:8])
}

// IsRuntimeComputedID 是否为 runtime 自行计算的稳定 id。
func IsRuntimeComputedID(id string) bool {
	return runtimeComputedIDRe.MatchString(strings.TrimSpace(id))
}

// CreateUserDevice 签发安装票并返回安装命令所需字段（不写终端、不占 deviceId）。
func (m *Manager) CreateUserDevice(userID, label, osHint string) (UserDeviceRecord, error) {
	return m.CreateUserDeviceSSH(userID, label, osHint, "", 0, "")
}

// CreateUserDeviceSSH 签发安装票；可附带 SSH 主机元数据（不存密钥）。同用户非平台票只保留最新一张。
func (m *Manager) CreateUserDeviceSSH(userID, label, osHint, sshHost string, sshPort int, sshUser string) (UserDeviceRecord, error) {
	if m == nil || m.userDevices == nil {
		return UserDeviceRecord{}, errors.New("user device store unavailable")
	}
	userID = strings.TrimSpace(userID)
	if err := ValidateUser(userID); err != nil {
		return UserDeviceRecord{}, err
	}
	label = strings.TrimSpace(label)
	if label == "" {
		label = "本机"
	}
	osHint = strings.ToLower(strings.TrimSpace(osHint))
	sshHost = strings.TrimSpace(sshHost)
	sshUser = strings.TrimSpace(sshUser)
	if sshHost != "" {
		if sshPort <= 0 {
			sshPort = 22
		}
		if sshUser == "" {
			return UserDeviceRecord{}, errors.New("sshUser is required")
		}
		if label == "本机" {
			label = sshHost
		}
		if osHint == "" {
			osHint = "linux"
		}
	}

	tok, err := newDeviceToken()
	if err != nil {
		return UserDeviceRecord{}, err
	}
	ticket := installTicket{
		Token:     tok,
		Label:     label,
		OSHint:    osHint,
		CreatedAt: time.Now().UTC(),
		SSHHost:   sshHost,
		SSHPort:   sshPort,
		SSHUser:   sshUser,
	}

	m.userDevices.mu.Lock()
	devices, tickets, err := m.userDevices.loadAll(userID)
	if err != nil {
		m.userDevices.mu.Unlock()
		return UserDeviceRecord{}, err
	}
	// 用户安装票只留最新一张，避免点 + 堆积。
	kept := tickets[:0]
	for _, t := range tickets {
		if t.ManagedByPlatform {
			kept = append(kept, t)
		}
	}
	tickets = append(kept, ticket)
	if err := m.userDevices.saveAll(userID, devices, tickets); err != nil {
		m.userDevices.mu.Unlock()
		return UserDeviceRecord{}, err
	}
	m.userDevices.mu.Unlock()
	return recordFromTicket(ticket), nil
}

// ClaimUserDevice 将安装票/旧 enroll 令牌绑定到 runtime 算出的 rt-*；同机再添加则换令牌、保留 id。
func (m *Manager) ClaimUserDevice(userID, token, claimedID string) (UserDeviceRecord, error) {
	if m == nil || m.userDevices == nil {
		return UserDeviceRecord{}, errors.New("user device store unavailable")
	}
	userID = strings.TrimSpace(userID)
	token = strings.TrimSpace(token)
	claimedID = strings.TrimSpace(claimedID)
	if err := ValidateUser(userID); err != nil {
		return UserDeviceRecord{}, err
	}
	if token == "" {
		return UserDeviceRecord{}, errors.New("token is required")
	}
	if !IsRuntimeComputedID(claimedID) {
		return UserDeviceRecord{}, errInvalidClaimedID
	}

	m.userDevices.mu.Lock()
	devices, tickets, err := m.userDevices.loadAll(userID)
	if err != nil {
		m.userDevices.mu.Unlock()
		return UserDeviceRecord{}, err
	}

	ticketIdx := -1
	for i, t := range tickets {
		if subtle.ConstantTimeCompare([]byte(t.Token), []byte(token)) == 1 {
			ticketIdx = i
			break
		}
	}
	deviceIdx := -1
	existIdx := -1
	for i, row := range devices {
		if subtle.ConstantTimeCompare([]byte(row.Token), []byte(token)) == 1 {
			deviceIdx = i
		}
		if row.DeviceID == claimedID {
			existIdx = i
		}
	}
	if ticketIdx < 0 && deviceIdx < 0 {
		m.userDevices.mu.Unlock()
		return UserDeviceRecord{}, errUserDeviceNotFound
	}

	var meta UserDeviceRecord
	enrollID := ""
	if ticketIdx >= 0 {
		meta = recordFromTicket(tickets[ticketIdx])
	} else {
		meta = devices[deviceIdx]
		enrollID = meta.DeviceID
	}

	var out UserDeviceRecord
	if existIdx >= 0 {
		// 同机已有 rt-*：用新 token 覆盖，丢掉安装票 / 旧 token 行。
		devices[existIdx].Token = token
		devices[existIdx].PendingUninstall = false
		if meta.ManagedByPlatform {
			devices[existIdx].ManagedByPlatform = true
		}
		if flavor := strings.TrimSpace(meta.PlatformFlavor); flavor != "" {
			devices[existIdx].PlatformFlavor = NormalizePlatformFlavor(flavor)
		}
		if label := strings.TrimSpace(meta.Label); label != "" {
			devices[existIdx].Label = label
		}
		if osHint := strings.TrimSpace(meta.OSHint); osHint != "" {
			devices[existIdx].OSHint = osHint
		}
		if meta.SSHHost != "" {
			devices[existIdx].SSHHost = meta.SSHHost
			devices[existIdx].SSHPort = meta.SSHPort
			devices[existIdx].SSHUser = meta.SSHUser
		}
		out = devices[existIdx]
		if deviceIdx >= 0 && deviceIdx != existIdx {
			next := make([]UserDeviceRecord, 0, len(devices)-1)
			for i, row := range devices {
				if i == deviceIdx {
					continue
				}
				next = append(next, row)
			}
			devices = next
		}
	} else if deviceIdx >= 0 {
		devices[deviceIdx].DeviceID = claimedID
		devices[deviceIdx].PendingUninstall = false
		out = devices[deviceIdx]
	} else {
		out = UserDeviceRecord{
			DeviceID:          claimedID,
			Token:             token,
			Label:             meta.Label,
			OSHint:            meta.OSHint,
			CreatedAt:         meta.CreatedAt,
			SSHHost:           meta.SSHHost,
			SSHPort:           meta.SSHPort,
			SSHUser:           meta.SSHUser,
			ManagedByPlatform: meta.ManagedByPlatform,
			PlatformFlavor:    meta.PlatformFlavor,
		}
		if out.CreatedAt.IsZero() {
			out.CreatedAt = time.Now().UTC()
		}
		devices = append(devices, out)
	}

	if ticketIdx >= 0 {
		nextTickets := make([]installTicket, 0, len(tickets)-1)
		for i, t := range tickets {
			if i == ticketIdx {
				continue
			}
			nextTickets = append(nextTickets, t)
		}
		tickets = nextTickets
	}

	if err := m.userDevices.saveAll(userID, devices, tickets); err != nil {
		m.userDevices.mu.Unlock()
		return UserDeviceRecord{}, err
	}
	m.userDevices.mu.Unlock()

	if enrollID != "" && enrollID != claimedID {
		if IsEnrollDeviceID(enrollID) {
			_ = m.migrateEnrollTerminal(userID, enrollID, claimedID, out.Label)
		} else if IsRuntimeComputedID(enrollID) {
			if reg := m.Devices(); reg != nil {
				reg.Kick(enrollID)
			}
			_ = m.DeleteTerminal(userID, enrollID)
		}
	}
	return out, nil
}

// ListUserDevices 列出已绑定设备（rt-*；不含安装票）。
func (m *Manager) ListUserDevices(userID string) ([]UserDeviceRecord, error) {
	if m == nil || m.userDevices == nil {
		return nil, errors.New("user device store unavailable")
	}
	userID = strings.TrimSpace(userID)
	if err := ValidateUser(userID); err != nil {
		return nil, err
	}
	m.userDevices.mu.Lock()
	defer m.userDevices.mu.Unlock()
	devices, _, err := m.userDevices.loadAll(userID)
	return devices, err
}

// GetUserDevice 取单台已绑定设备记录。
func (m *Manager) GetUserDevice(userID, deviceID string) (UserDeviceRecord, error) {
	rows, err := m.ListUserDevices(userID)
	if err != nil {
		return UserDeviceRecord{}, err
	}
	deviceID = strings.TrimSpace(deviceID)
	for _, row := range rows {
		if row.DeviceID == deviceID {
			return row, nil
		}
	}
	return UserDeviceRecord{}, errUserDeviceNotFound
}

// GetUserDeviceByToken 按令牌取记录（已绑定或安装票；票的 DeviceID 为空）。
func (m *Manager) GetUserDeviceByToken(userID, token string) (UserDeviceRecord, error) {
	if m == nil || m.userDevices == nil {
		return UserDeviceRecord{}, errors.New("user device store unavailable")
	}
	userID = strings.TrimSpace(userID)
	token = strings.TrimSpace(token)
	if err := ValidateUser(userID); err != nil {
		return UserDeviceRecord{}, err
	}
	m.userDevices.mu.Lock()
	defer m.userDevices.mu.Unlock()
	devices, tickets, err := m.userDevices.loadAll(userID)
	if err != nil {
		return UserDeviceRecord{}, err
	}
	for _, row := range devices {
		if subtle.ConstantTimeCompare([]byte(row.Token), []byte(token)) == 1 {
			return row, nil
		}
	}
	for _, t := range tickets {
		if subtle.ConstantTimeCompare([]byte(t.Token), []byte(token)) == 1 {
			return recordFromTicket(t), nil
		}
	}
	return UserDeviceRecord{}, errUserDeviceNotFound
}

// DeleteUserDevice 吊销令牌并解绑终端记录。
func (m *Manager) DeleteUserDevice(userID, deviceID string) error {
	if m == nil || m.userDevices == nil {
		return errors.New("user device store unavailable")
	}
	userID = strings.TrimSpace(userID)
	deviceID = strings.TrimSpace(deviceID)
	if err := ValidateUser(userID); err != nil {
		return err
	}
	if deviceID == "" {
		return errors.New("deviceId is required")
	}
	m.userDevices.mu.Lock()
	devices, tickets, err := m.userDevices.loadAll(userID)
	if err != nil {
		m.userDevices.mu.Unlock()
		return err
	}
	next := devices[:0]
	found := false
	for _, row := range devices {
		if row.DeviceID == deviceID {
			found = true
			continue
		}
		next = append(next, row)
	}
	if !found {
		m.userDevices.mu.Unlock()
		return errUserDeviceNotFound
	}
	err = m.userDevices.saveAll(userID, next, tickets)
	m.userDevices.mu.Unlock()
	if err != nil {
		return err
	}
	_ = m.DeleteTerminal(userID, deviceID)
	return nil
}

// VerifyUserDeviceToken 校验令牌；已绑定返回 rt-*，安装票返回空 deviceId（待 claim）。
func (m *Manager) VerifyUserDeviceToken(userID, token string) (deviceID string, ok bool) {
	rec, err := m.GetUserDeviceByToken(userID, token)
	if err != nil {
		return "", false
	}
	return rec.DeviceID, true
}

// ReissuePlatformLinuxDevice 吊销该品类已绑定设备与旧票，签发新安装票（DeviceID 空，待 runtime claim）。
// 用于 machine-id 漂移导致「token 只认旧 rt-*」时重建云桌面连回。
func (m *Manager) ReissuePlatformLinuxDevice(userID string, flavor ...string) (UserDeviceRecord, error) {
	if m == nil || m.userDevices == nil {
		return UserDeviceRecord{}, errors.New("user device store unavailable")
	}
	userID = strings.TrimSpace(userID)
	if err := ValidateUser(userID); err != nil {
		return UserDeviceRecord{}, err
	}
	want := PlatformFlavorUbuntu
	if len(flavor) > 0 {
		want = NormalizePlatformFlavor(flavor[0])
	}
	tok, err := newDeviceToken()
	if err != nil {
		return UserDeviceRecord{}, err
	}
	ticket := installTicket{
		Token:             tok,
		Label:             PlatformFlavorLabel(want),
		OSHint:            "linux",
		CreatedAt:         time.Now().UTC(),
		ManagedByPlatform: true,
		PlatformFlavor:    want,
	}

	m.userDevices.mu.Lock()
	devices, tickets, err := m.userDevices.loadAll(userID)
	if err != nil {
		m.userDevices.mu.Unlock()
		return UserDeviceRecord{}, err
	}
	var removed []string
	nextDev := make([]UserDeviceRecord, 0, len(devices))
	for _, row := range devices {
		if platformDeviceMatchesFlavor(row.ManagedByPlatform, row.OSHint, row.PlatformFlavor, want) {
			if id := strings.TrimSpace(row.DeviceID); id != "" {
				removed = append(removed, id)
			}
			continue
		}
		nextDev = append(nextDev, row)
	}
	nextTickets := make([]installTicket, 0, len(tickets)+1)
	for _, t := range tickets {
		if platformDeviceMatchesFlavor(t.ManagedByPlatform, t.OSHint, t.PlatformFlavor, want) {
			continue
		}
		nextTickets = append(nextTickets, t)
	}
	nextTickets = append(nextTickets, ticket)
	if err := m.userDevices.saveAll(userID, nextDev, nextTickets); err != nil {
		m.userDevices.mu.Unlock()
		return UserDeviceRecord{}, err
	}
	m.userDevices.mu.Unlock()

	for _, id := range removed {
		if reg := m.Devices(); reg != nil {
			reg.Kick(id)
		}
		_ = m.DeleteTerminal(userID, id)
	}
	return recordFromTicket(ticket), nil
}

// EnsurePlatformLinuxDevice 保证用户有指定品类的平台 Linux 安装票或已绑定设备。
// flavor 空则按 ubuntu（兼容旧调用）。
func (m *Manager) EnsurePlatformLinuxDevice(userID string, flavor ...string) (UserDeviceRecord, error) {
	if m == nil || m.userDevices == nil {
		return UserDeviceRecord{}, errors.New("user device store unavailable")
	}
	userID = strings.TrimSpace(userID)
	if err := ValidateUser(userID); err != nil {
		return UserDeviceRecord{}, err
	}
	want := PlatformFlavorUbuntu
	if len(flavor) > 0 {
		want = NormalizePlatformFlavor(flavor[0])
	}

	m.userDevices.mu.Lock()
	devices, tickets, err := m.userDevices.loadAll(userID)
	if err != nil {
		m.userDevices.mu.Unlock()
		return UserDeviceRecord{}, err
	}
	for _, row := range devices {
		if platformDeviceMatchesFlavor(row.ManagedByPlatform, row.OSHint, row.PlatformFlavor, want) {
			m.userDevices.mu.Unlock()
			return row, nil
		}
	}
	for _, t := range tickets {
		if platformDeviceMatchesFlavor(t.ManagedByPlatform, t.OSHint, t.PlatformFlavor, want) {
			m.userDevices.mu.Unlock()
			return recordFromTicket(t), nil
		}
	}
	m.userDevices.mu.Unlock()

	// 迁移：仅 ubuntu 品类认领旧 docker-runtime-device.json。
	if want == PlatformFlavorUbuntu {
		if legacy := readLegacyDockerDeviceID(m.agentsRoot, userID); legacy != "" {
			if rec, err := m.adoptLegacyDockerDevice(userID, legacy); err == nil {
				return rec, nil
			}
		}
	}

	tok, err := newDeviceToken()
	if err != nil {
		return UserDeviceRecord{}, err
	}
	ticket := installTicket{
		Token:             tok,
		Label:             PlatformFlavorLabel(want),
		OSHint:            "linux",
		CreatedAt:         time.Now().UTC(),
		ManagedByPlatform: true,
		PlatformFlavor:    want,
	}
	m.userDevices.mu.Lock()
	devices, tickets, err = m.userDevices.loadAll(userID)
	if err != nil {
		m.userDevices.mu.Unlock()
		return UserDeviceRecord{}, err
	}
	for _, row := range devices {
		if platformDeviceMatchesFlavor(row.ManagedByPlatform, row.OSHint, row.PlatformFlavor, want) {
			m.userDevices.mu.Unlock()
			return row, nil
		}
	}
	for _, t := range tickets {
		if platformDeviceMatchesFlavor(t.ManagedByPlatform, t.OSHint, t.PlatformFlavor, want) {
			m.userDevices.mu.Unlock()
			return recordFromTicket(t), nil
		}
	}
	tickets = append(tickets, ticket)
	if err := m.userDevices.saveAll(userID, devices, tickets); err != nil {
		m.userDevices.mu.Unlock()
		return UserDeviceRecord{}, err
	}
	m.userDevices.mu.Unlock()
	return recordFromTicket(ticket), nil
}

func readLegacyDockerDeviceID(agentsRoot, userID string) string {
	dir, err := UserDir(agentsRoot, userID)
	if err != nil {
		return ""
	}
	raw, err := os.ReadFile(filepath.Join(dir, "docker-runtime-device.json"))
	if err != nil {
		return ""
	}
	var file struct {
		DeviceID string `json:"deviceId"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		return ""
	}
	id := strings.TrimSpace(file.DeviceID)
	if !IsRuntimeComputedID(id) {
		return ""
	}
	return id
}

func (m *Manager) adoptLegacyDockerDevice(userID, deviceID string) (UserDeviceRecord, error) {
	tok, err := newDeviceToken()
	if err != nil {
		return UserDeviceRecord{}, err
	}
	rec := UserDeviceRecord{
		DeviceID:          deviceID,
		Token:             tok,
		Label:             PlatformFlavorLabel(PlatformFlavorUbuntu),
		OSHint:            "linux",
		CreatedAt:         time.Now().UTC(),
		ManagedByPlatform: true,
		PlatformFlavor:    PlatformFlavorUbuntu,
	}
	m.userDevices.mu.Lock()
	defer m.userDevices.mu.Unlock()
	devices, tickets, err := m.userDevices.loadAll(userID)
	if err != nil {
		return UserDeviceRecord{}, err
	}
	for i := range devices {
		if devices[i].ManagedByPlatform || devices[i].DeviceID == deviceID {
			devices[i].ManagedByPlatform = true
			if strings.TrimSpace(devices[i].OSHint) == "" {
				devices[i].OSHint = "linux"
			}
			if err := m.userDevices.saveAll(userID, devices, tickets); err != nil {
				return UserDeviceRecord{}, err
			}
			return devices[i], nil
		}
	}
	devices = append(devices, rec)
	if err := m.userDevices.saveAll(userID, devices, tickets); err != nil {
		return UserDeviceRecord{}, err
	}
	return rec, nil
}

// ResolveRuntimeBearer 解析 Bearer：用户设备令牌 → client（安装票时 deviceId 为空，待 register claim）。
func ResolveRuntimeBearer(mgr *Manager, userID, token string) (deviceID, kindHint string, ok bool) {
	userID = strings.TrimSpace(userID)
	token = strings.TrimSpace(token)
	if userID == "" || token == "" || mgr == nil {
		return "", "", false
	}
	if id, ok := mgr.VerifyUserDeviceToken(userID, token); ok {
		return id, DeviceKindClient, true
	}
	return "", "", false
}

// AgentsRoot 返回 agents 根目录。
func (m *Manager) AgentsRoot() string {
	if m == nil {
		return ""
	}
	return m.agentsRoot
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// InstallCommand 按 OS 提示生成复制用的安装命令（含 userId，供公开 install 脚本鉴权）。
func InstallCommand(origin, userID, token, osHint string) string {
	cmds := InstallCommands(origin, userID, token)
	osHint = strings.ToLower(strings.TrimSpace(osHint))
	switch {
	case osHint == "windows" || strings.HasPrefix(osHint, "win"):
		return cmds["windows"]
	case osHint == "darwin" || osHint == "macos" || osHint == "mac":
		return cmds["mac"]
	case osHint == "android":
		return cmds["android"]
	default:
		return cmds["linux"]
	}
}

// InstallCommands 返回 Windows / macOS / Linux / Android 安装命令（unix 系共用 install.sh，由目标机探测 OS/arch）。
func InstallCommands(origin, userID, token string) map[string]string {
	origin = strings.TrimRight(strings.TrimSpace(origin), "/")
	userID = strings.TrimSpace(userID)
	token = strings.TrimSpace(token)
	q := "userId=" + userID + "&token=" + token
	// 网关自签证书：外层带 -k（Win10+ 自带 curl.exe），与脚本内下载一致。
	// Windows：先落盘再 -File 执行，避免 curl|iex 弄坏脚本。
	sh := fmt.Sprintf(`curl -kfsSL "%s/api/runtime/install.sh?%s" | bash`, origin, q)
	win := fmt.Sprintf(
		// ";" 之后无论下载成败都会执行；下载失败时若 TEMP 里留着上一次的 autoai-install.ps1，就会跑旧脚本（旧 token）。
		// 用 $LASTEXITCODE 判断（Windows PowerShell 5.1 没有 &&），下载失败就提示并不执行。
		`curl.exe -kfsSL "%s/api/runtime/install.ps1?%s" -o "$env:TEMP\autoai-install.ps1"; if ($LASTEXITCODE -eq 0) { powershell -NoProfile -ExecutionPolicy Bypass -File "$env:TEMP\autoai-install.ps1" } else { Write-Host "autoai: install script download failed; not running the installer" }`,
		origin, q,
	)
	return map[string]string{
		"windows": win,
		"mac":     sh,
		"linux":   sh,
		"android": sh,
	}
}
