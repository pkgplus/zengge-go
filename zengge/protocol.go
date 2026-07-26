package zengge

import (
	"crypto/aes"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

// Telink Mesh 协议常量
const (
	// GATT UUIDs
	ServiceUUID     = "00010203-0405-0607-0809-0a0b0c0d1910"
	PairCharUUID    = "00010203-0405-0607-0809-0a0b0c0d1914"
	CommandCharUUID = "00010203-0405-0607-0809-0a0b0c0d1912"
	NotifyCharUUID  = "00010203-0405-0607-0809-0a0b0c0d1911"
	OTACharUUID     = "00010203-0405-0607-0809-0a0b0c0d1913"

	// 配对操作码
	OpPairReq     = 0x01
	OpPairRsp     = 0x02
	OpPairReject  = 0x03
	OpPairNetName = 0x04
	OpPairPass    = 0x05
	OpPairLTK     = 0x06
	OpPairConfirm = 0x07
	OpPairLTKReq  = 0x08
	OpPairLTKRsp  = 0x09
	OpPairDelete  = 0x0A
	OpPairDelRsp  = 0x0B
	OpPairEncReq  = 0x0C
	OpPairEncRsp  = 0x0D
	OpPairEncFail = 0x0E

	// 控制操作码
	OpCtrlOnOff         = 0xD0 // 开关
	OpCtrlSetLum        = 0xD2 // 设置亮度和颜色
	OpCtrlStatusQuery   = 0xDA // 状态查询
	OpCtrlStatusRsp     = 0xDB // 状态响应
	OpCtrlOnlineStatus  = 0xDC // 在线状态上报
	OpCtrlGroupQuery    = 0xDD // 组ID查询
	OpCtrlSetAddress    = 0xE0 // 设置设备地址
	OpCtrlNotifyAddr    = 0xE1 // 通知设备地址信息
	OpCtrlSetRGB        = 0xE2 // 配置RGB值
	OpCtrlKickOut       = 0xE3 // 踢出/恢复出厂
	OpCtrlSetTime       = 0xE4 // 设置设备时间
	OpCtrlAlarm         = 0xE5 // 闹钟操作
	OpCtrlGetAlarm      = 0xE6 // 获取闹钟
	OpCtrlAlarmRsp      = 0xE7 // 闹钟响应
	OpCtrlGetTime       = 0xE8 // 获取设备时间
	OpCtrlTimeRsp       = 0xE9 // 时间响应
	OpCtrlUserAll       = 0xEA // 用户全量
	OpCtrlUserAllNotify = 0xEB // 用户全量通知
	OpCtrlScene         = 0xEE // 场景操作
	OpCtrlLoadScene     = 0xEF // 加载场景
	OpCtrlGetScene      = 0xC0 // 获取场景
	OpCtrlSceneRsp      = 0xC1 // 场景响应
	OpCtrlGetVersion    = 0xC8 // 获取版本

	// 厂商ID (Telink)
	VendorID = 0x1102
)

// 默认 LTK (Telink 默认)
var DefaultLTK = []byte{0xC0, 0xC1, 0xC2, 0xC3, 0xC4, 0xC5, 0xC6, 0xC7, 0xD8, 0xD9, 0xDA, 0xDB, 0xDC, 0xDD, 0xDE, 0xDF}

// MeshConfig Mesh 网络配置
type MeshConfig struct {
	MeshID   uint16 // Mesh ID
	Name     string // Mesh 名称 (最多16字节)
	Password string // Mesh 密码 (最多16字节)
	LTK      []byte // 长期密钥 (16字节)
}

// DeviceInfo 设备信息
type DeviceInfo struct {
	Name        string // 设备名称
	MAC         string // 蓝牙 MAC 地址
	MeshAddress uint16 // Mesh 网络地址
	DeviceType  uint16 // Product ID（例如 0x80D1）
	ControlType uint8  // 固件控制类型（例如 0x0F）
}

// Command 命令结构
type Command struct {
	OpCode  byte   // 操作码
	Params  []byte // 参数
	NoRsp   bool   // 是否不需要响应
	Timeout int    // 超时时间(ms)
}

// LightStatus 灯状态
type LightStatus struct {
	Online          bool  // 设备是否在线
	IsOn            bool  // 开关状态
	Brightness      uint8 // 亮度 (0-100)
	BrightnessKnown bool  // 当前响应是否包含亮度
	Red             uint8 // 红色 (0-255)
	Green           uint8 // 绿色 (0-255)
	Blue            uint8 // 蓝色 (0-255)
	White           uint8 // 白色 (0-255)
}

// Session 会话密钥
type Session struct {
	Key       []byte // 会话密钥
	Random    []byte // 随机数
	SeqNum    uint32 // 序列号
	Connected bool   // 连接状态
	mu        sync.Mutex
}

// reverseBytes 反转字节数组
func reverseBytes(b []byte) []byte {
	if b == nil {
		return nil
	}
	result := make([]byte, len(b))
	for i := 0; i < len(b); i++ {
		result[len(b)-1-i] = b[i]
	}
	return result
}

// reverseBytesInPlace 原地反转字节数组
func reverseBytesInPlace(b []byte, start, end int) {
	for start < end {
		b[start], b[end] = b[end], b[start]
		start++
		end--
	}
}

// meshEncrypt performs the Telink hardware-compatible AES operation:
// reverse key and input, AES-128-ECB, then reverse the output.
func meshEncrypt(key, plaintext []byte) ([]byte, error) {
	if len(key) != 16 || len(plaintext) != 16 {
		return nil, errors.New("key and plaintext must be 16 bytes")
	}
	block, err := aes.NewCipher(reverseBytes(key))
	if err != nil {
		return nil, err
	}
	ciphertext := make([]byte, 16)
	block.Encrypt(ciphertext, reverseBytes(plaintext))
	return reverseBytes(ciphertext), nil
}

// aesEncryptECB is retained for mesh-setting compatibility.
func aesEncryptECB(key, plaintext []byte) ([]byte, error) {
	return meshEncrypt(key, plaintext)
}

// generateSessionKey 生成会话密钥
// 对应 Java 代码中的 W() 方法
func generateSessionKey(meshName, meshPass []byte, randomA, randomB []byte) ([]byte, error) {
	if len(meshName) != 16 || len(meshPass) != 16 {
		return nil, errors.New("meshName and meshPass must be 16 bytes")
	}
	if len(randomA) != 8 || len(randomB) != 8 {
		return nil, errors.New("random must be 8 bytes")
	}

	// 构建 namePass = meshName XOR meshPass
	namePass := make([]byte, 16)
	for i := 0; i < 16; i++ {
		namePass[i] = meshName[i] ^ meshPass[i]
	}

	// Final session key = Telink AES(namePass, randomA || randomB).
	keyMaterial := make([]byte, 16)
	copy(keyMaterial, randomA)
	copy(keyMaterial[8:], randomB)
	return meshEncrypt(namePass, keyMaterial)
}

// parseMAC returns the MAC in Telink wire order (display-order bytes reversed).
func parseMAC(mac string) ([]byte, error) {
	raw := strings.NewReplacer(":", "", "-", "").Replace(mac)
	b, err := hex.DecodeString(raw)
	if err != nil || len(b) != 6 {
		return nil, fmt.Errorf("invalid MAC address %q", mac)
	}
	return reverseBytes(b), nil
}

func makeChecksum(key, nonce, payload []byte) ([]byte, error) {
	block := make([]byte, 16)
	copy(block, nonce)
	block[len(nonce)] = byte(len(payload))
	check, err := meshEncrypt(key, block)
	if err != nil {
		return nil, err
	}
	for offset := 0; offset < len(payload); offset += 16 {
		end := offset + 16
		if end > len(payload) {
			end = len(payload)
		}
		for i, b := range payload[offset:end] {
			check[i] ^= b
		}
		check, err = meshEncrypt(key, check)
		if err != nil {
			return nil, err
		}
	}
	return check, nil
}

func cryptPayload(key, nonce, payload []byte) ([]byte, error) {
	counter := make([]byte, 16)
	copy(counter[1:], nonce)
	result := make([]byte, len(payload))
	for offset := 0; offset < len(payload); offset += 16 {
		stream, err := meshEncrypt(key, counter)
		if err != nil {
			return nil, err
		}
		end := offset + 16
		if end > len(payload) {
			end = len(payload)
		}
		for i := offset; i < end; i++ {
			result[i] = payload[i] ^ stream[i-offset]
		}
		counter[0]++
	}
	return result, nil
}

// encryptCommand applies the Telink authenticated command format.
func encryptCommand(sessionKey, macAddr []byte, seqNum uint32, data []byte) ([]byte, error) {
	if len(sessionKey) != 16 || len(macAddr) != 6 || len(data) != 20 {
		return nil, errors.New("invalid key, MAC, or command length")
	}
	nonce := []byte{macAddr[0], macAddr[1], macAddr[2], macAddr[3], 1,
		byte(seqNum), byte(seqNum >> 8), byte(seqNum >> 16)}
	payload := data[5:20]
	check, err := makeChecksum(sessionKey, nonce, payload)
	if err != nil {
		return nil, err
	}
	encrypted, err := cryptPayload(sessionKey, nonce, payload)
	if err != nil {
		return nil, err
	}
	packet := make([]byte, 20)
	copy(packet[:3], data[:3])
	copy(packet[3:5], check[:2])
	copy(packet[5:], encrypted)
	return packet, nil
}

// decryptNotification decrypts and authenticates a Telink notification.
func decryptNotification(sessionKey, macAddr, data []byte) ([]byte, error) {
	if len(sessionKey) != 16 || len(macAddr) != 6 || len(data) < 8 {
		return nil, errors.New("invalid key, MAC, or notification length")
	}
	nonce := make([]byte, 8)
	copy(nonce[:3], macAddr[:3])
	copy(nonce[3:], data[:5])
	payload, err := cryptPayload(sessionKey, nonce, data[7:])
	if err != nil {
		return nil, err
	}
	check, err := makeChecksum(sessionKey, nonce, payload)
	if err != nil {
		return nil, err
	}
	if data[5] != check[0] || data[6] != check[1] {
		return nil, errors.New("notification authentication failed")
	}
	result := append([]byte(nil), data[:7]...)
	return append(result, payload...), nil
}

// BuildCommandPacket 构建命令数据包
// 对应 Java 代码中的 i0() 方法
func BuildCommandPacket(seqNum uint32, destAddr uint16, opCode byte, params []byte) []byte {
	vendorID := VendorID

	// 构建20字节基础数据包
	packet := make([]byte, 20)

	// 序列号 (3字节, 小端)
	packet[0] = byte(seqNum & 0xFF)
	packet[1] = byte((seqNum >> 8) & 0xFF)
	packet[2] = byte((seqNum >> 16) & 0xFF)

	// 保留字节
	packet[3] = 0
	packet[4] = 0

	// 目标地址 (2字节, 小端)
	packet[5] = byte(destAddr & 0xFF)
	packet[6] = byte((destAddr >> 8) & 0xFF)

	// 操作码 (带标志位)
	packet[7] = opCode | 0xC0

	// 厂商ID (2字节, 大端)
	packet[8] = byte((vendorID >> 8) & 0xFF)
	packet[9] = byte(vendorID & 0xFF)

	// 参数
	if params != nil {
		copy(packet[10:], params)
	}

	return packet
}

// BuildOnOffCommand 构建开关命令
func BuildOnOffCommand(seqNum uint32, destAddr uint16, isOn bool) []byte {
	var params []byte
	if isOn {
		params = []byte{0x01, 0x00, 0x00} // 开
	} else {
		params = []byte{0x00, 0x00, 0x00} // 关
	}
	return BuildCommandPacket(seqNum, destAddr, OpCtrlOnOff, params)
}

// BuildBrightnessCommand 构建亮度命令
func BuildBrightnessCommand(seqNum uint32, destAddr uint16, brightness uint8) []byte {
	// 亮度值 0-100
	if brightness > 100 {
		brightness = 100
	}
	params := []byte{brightness, 0x00, 0x00}
	return BuildCommandPacket(seqNum, destAddr, OpCtrlSetLum, params)
}

// BuildRGBCommand 构建RGB颜色命令
func BuildRGBCommand(seqNum uint32, destAddr uint16, r, g, b uint8) []byte {
	params := []byte{0x04, r, g, b} // 0x04 = RGB模式
	return BuildCommandPacket(seqNum, destAddr, OpCtrlSetLum, params)
}

// BuildWhiteCommand 构建白光命令
func BuildWhiteCommand(seqNum uint32, destAddr uint16, white uint8) []byte {
	// 白光值 0-255
	params := []byte{0x05, white, 0x00, 0x00} // 0x05 = 白光模式
	return BuildCommandPacket(seqNum, destAddr, OpCtrlSetLum, params)
}

// BuildStatusQueryCommand 构建状态查询命令
func BuildStatusQueryCommand(seqNum uint32, destAddr uint16) []byte {
	return BuildCommandPacket(seqNum, destAddr, OpCtrlStatusQuery, nil)
}

// ParseStatusResponse 解析状态响应
func ParseStatusResponse(data []byte) (*LightStatus, error) {
	if len(data) < 10 {
		return nil, errors.New("data too short")
	}

	// 检查操作码
	if data[7] != (OpCtrlStatusRsp | 0xC0) {
		return nil, fmt.Errorf("unexpected opcode: 0x%02X", data[7])
	}

	// 0xDB contains binary output/channel states. On the 0x0F dimmer the
	// bytes are all 0x00 while off and 0xFF while on; they are not
	// brightness or RGB values.
	status := &LightStatus{Online: true}
	end := len(data)
	if end > 16 {
		end = 16
	}
	for _, value := range data[10:end] {
		if value != 0 {
			status.IsOn = true
			break
		}
	}
	return status, nil
}

// ParseOnlineStatusReport parses the APK's 0xDC online-status format. The
// payload contains two five-byte node records: address, online marker,
// brightness/power, mode, and mode value.
func ParseOnlineStatusReport(data []byte, meshAddress uint16) (*LightStatus, error) {
	if len(data) < 20 {
		return nil, errors.New("data too short")
	}
	if data[7] != (OpCtrlOnlineStatus | 0xC0) {
		return nil, fmt.Errorf("unexpected opcode: 0x%02X", data[7])
	}
	for offset := 10; offset < 20; offset += 5 {
		record := data[offset : offset+5]
		if uint16(record[0]) != meshAddress {
			continue
		}
		brightness := record[2]
		return &LightStatus{
			Online:          record[1] != 0,
			IsOn:            brightness > 0,
			Brightness:      brightness,
			BrightnessKnown: true,
		}, nil
	}
	return nil, errors.New("device not present in online status report")
}

// BuildPairEncRequest 构建配对加密请求
// 对应 Java 代码中的 Z() 方法
func BuildPairEncRequest(meshName, meshPass []byte) ([]byte, []byte, error) {
	if len(meshName) != 16 || len(meshPass) != 16 {
		return nil, nil, errors.New("meshName and meshPass must be 16 bytes")
	}

	// 生成随机数
	random := make([]byte, 8)
	if _, err := rand.Read(random); err != nil {
		return nil, nil, err
	}

	// namePass = meshName XOR meshPass
	namePass := make([]byte, 16)
	for i := 0; i < 16; i++ {
		namePass[i] = meshName[i] ^ meshPass[i]
	}

	// 使用随机数作为密钥加密 namePass
	key := make([]byte, 16)
	copy(key, random)
	enc, err := aesEncryptECB(key, namePass)
	if err != nil {
		return nil, nil, err
	}

	// Build request: [0x0C] + random(8) + first 8 bytes of Telink AES output.
	req := make([]byte, 17)
	req[0] = OpPairEncReq
	copy(req[1:], random)
	copy(req[9:], enc[:8])

	return req, random, nil
}

func verifyPairResponse(meshName, meshPass, response []byte) error {
	if len(response) < 17 || response[0] != OpPairEncRsp {
		return ErrInvalidResponse
	}
	namePass := make([]byte, 16)
	for i := range namePass {
		namePass[i] = meshName[i] ^ meshPass[i]
	}
	serverKey := make([]byte, 16)
	copy(serverKey, response[1:9])
	enc, err := meshEncrypt(serverKey, namePass)
	if err != nil {
		return err
	}
	for i := 0; i < 8; i++ {
		if response[9+i] != enc[i] {
			return errors.New("pair response authentication failed")
		}
	}
	return nil
}

// BuildSetMeshPacket 构建设置Mesh数据包
// 对应 Java 代码中的 d0() 方法
func BuildSetMeshPacket(sessionKey []byte, opCode byte, data []byte) ([]byte, error) {
	if len(sessionKey) != 16 {
		return nil, errors.New("session key must be 16 bytes")
	}
	if len(data) != 16 {
		return nil, errors.New("data must be 16 bytes")
	}

	// 使用会话密钥加密数据
	enc, err := aesEncryptECB(sessionKey, data)
	if err != nil {
		return nil, err
	}

	packet := make([]byte, 17)
	packet[0] = opCode
	copy(packet[1:], enc)
	return packet, nil
}

// StringToMeshBytes 将字符串转换为16字节Mesh名称/密码
func StringToMeshBytes(s string) []byte {
	result := make([]byte, 16)
	copy(result, []byte(s))
	return result
}

// HexToBytes 十六进制字符串转字节数组
func HexToBytes(hexStr string) ([]byte, error) {
	if len(hexStr)%2 != 0 {
		return nil, errors.New("hex string must have even length")
	}
	result := make([]byte, len(hexStr)/2)
	for i := 0; i < len(hexStr); i += 2 {
		var b byte
		_, err := fmt.Sscanf(hexStr[i:i+2], "%02x", &b)
		if err != nil {
			return nil, err
		}
		result[i/2] = b
	}
	return result, nil
}

// BytesToHex 字节数组转十六进制字符串
func BytesToHex(data []byte) string {
	result := ""
	for _, b := range data {
		result += fmt.Sprintf("%02X", b)
	}
	return result
}

// NewSession 创建新会话
func NewSession() *Session {
	// LightController.R() in the APK randomizes the initial 24-bit mesh
	// sequence number. A fixed value can be discarded by firmware replay
	// protection when separate CLI connections repeatedly reuse it.
	var seed [3]byte
	_, err := rand.Read(seed[:])
	seq := uint32(seed[0]) | uint32(seed[1])<<8 | uint32(seed[2])<<16
	if err != nil {
		seq = uint32(time.Now().UnixNano()) & 0xFFFFFF
	}
	if seq == 0 {
		seq = 1
	} else if seq == 0xFFFFFF {
		seq = 0xFFFFFE
	}
	return &Session{SeqNum: seq}
}

// NextSeq 获取下一个序列号
func (s *Session) NextSeq() uint32 {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.SeqNum++
	if s.SeqNum > 0xFFFFFF {
		s.SeqNum = 1
	}
	return s.SeqNum
}

// SetKey 设置会话密钥
func (s *Session) SetKey(key []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Key = key
	s.Connected = true
}

// IsConnected 检查连接状态
func (s *Session) IsConnected() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.Connected
}

// KeyCopy returns a stable copy so encryption cannot race with Disconnect.
func (s *Session) KeyCopy() ([]byte, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.Connected || len(s.Key) != 16 {
		return nil, false
	}
	key := append([]byte(nil), s.Key...)
	return key, true
}

// Disconnect 断开连接
func (s *Session) Disconnect() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Connected = false
	s.Key = nil
}

// GeneratePairConfirm 生成配对确认
// 对应 Java 代码中 ResetCommandCallback 的确认逻辑
func GeneratePairConfirm(sessionKey, ltk, newName, newPass []byte) ([]byte, error) {
	if len(sessionKey) != 16 || len(ltk) != 16 || len(newName) != 16 || len(newPass) != 16 {
		return nil, errors.New("all keys must be 16 bytes")
	}

	// confirmData = ltk XOR newName XOR newPass
	confirmData := make([]byte, 16)
	for i := 0; i < 16; i++ {
		confirmData[i] = ltk[i] ^ newName[i] ^ newPass[i]
	}

	// 使用会话密钥加密
	enc, err := aesEncryptECB(sessionKey, confirmData)
	if err != nil {
		return nil, err
	}

	// 反转结果
	reverseBytesInPlace(enc, 0, len(enc)-1)

	return enc, nil
}

// VerifyPairConfirm 验证配对确认
func VerifyPairConfirm(sessionKey, confirmData, expected []byte) bool {
	if len(sessionKey) != 16 || len(confirmData) != 16 || len(expected) != 16 {
		return false
	}

	enc, err := aesEncryptECB(sessionKey, confirmData)
	if err != nil {
		return false
	}

	reverseBytesInPlace(enc, 0, len(enc)-1)

	for i := 0; i < 16; i++ {
		if enc[i] != expected[i] {
			return false
		}
	}

	return true
}

// CRC16 计算CRC16校验 (用于OTA)
func CRC16(data []byte) uint16 {
	var crc uint16 = 0xFFFF
	poly := uint16(0xA001) // 0x8005 的反转

	for _, b := range data {
		crc ^= uint16(b)
		for i := 0; i < 8; i++ {
			if crc&0x0001 != 0 {
				crc = (crc >> 1) ^ poly
			} else {
				crc >>= 1
			}
		}
	}

	return crc
}

// BuildOTAPacket 构建OTA数据包
func BuildOTAPacket(index int, data []byte) []byte {
	packet := make([]byte, len(data)+4)

	// 索引 (2字节, 小端)
	binary.LittleEndian.PutUint16(packet[0:], uint16(index))

	// 数据
	copy(packet[2:], data)

	// CRC16 (2字节, 小端)
	crc := CRC16(packet[:len(packet)-2])
	binary.LittleEndian.PutUint16(packet[len(packet)-2:], crc)

	return packet
}

// DefaultMeshConfig 默认Mesh配置
func DefaultMeshConfig() *MeshConfig {
	return &MeshConfig{
		MeshID:   VendorID,
		Name:     "telink_mesh1",
		Password: "123",
		LTK:      DefaultLTK,
	}
}

// ValidateMeshConfig 验证Mesh配置
func ValidateMeshConfig(config *MeshConfig) error {
	if config == nil {
		return errors.New("config is nil")
	}
	if len([]byte(config.Name)) == 0 || len([]byte(config.Name)) > 16 {
		return errors.New("mesh name must be 1-16 UTF-8 bytes")
	}
	if len([]byte(config.Password)) == 0 || len([]byte(config.Password)) > 16 {
		return errors.New("mesh password must be 1-16 UTF-8 bytes")
	}
	if len(config.LTK) != 0 && len(config.LTK) != 16 {
		return errors.New("LTK must be empty or 16 bytes")
	}
	return nil
}

// GetMeshNameBytes 获取Mesh名称字节数组
func (c *MeshConfig) GetMeshNameBytes() []byte {
	return StringToMeshBytes(c.Name)
}

// GetMeshPassBytes 获取Mesh密码字节数组
func (c *MeshConfig) GetMeshPassBytes() []byte {
	return StringToMeshBytes(c.Password)
}

// String 字符串表示
func (c *MeshConfig) String() string {
	return fmt.Sprintf("MeshConfig{ID:0x%04X, Name:[REDACTED], Pass:[REDACTED]}", c.MeshID)
}

// String 设备信息字符串
func (d *DeviceInfo) String() string {
	return fmt.Sprintf("Device{Name:%s, MAC:%s, Addr:0x%04X, Product:0x%04X, Control:0x%02X}", d.Name, d.MAC, d.MeshAddress, d.DeviceType, d.ControlType)
}

// String 灯状态字符串
func (s *LightStatus) String() string {
	if !s.BrightnessKnown {
		return fmt.Sprintf("Light{Online:%v, On:%v, Bright:unknown}", s.Online, s.IsOn)
	}
	return fmt.Sprintf("Light{Online:%v, On:%v, Bright:%d%%}", s.Online, s.IsOn, s.Brightness)
}

// ConnTimeout 连接超时时间
const ConnTimeout = 15 * time.Second

// CmdTimeout 命令超时时间
const CmdTimeout = 5 * time.Second

// ErrNotConnected 未连接错误
var ErrNotConnected = errors.New("not connected")

// ErrTimeout 超时错误
var ErrTimeout = errors.New("operation timeout")

// ErrInvalidResponse 无效响应错误
var ErrInvalidResponse = errors.New("invalid response")
