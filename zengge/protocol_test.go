package zengge

import (
	"bytes"
	"strings"
	"testing"
)

func TestReverseBytes(t *testing.T) {
	tests := []struct {
		name     string
		input    []byte
		expected []byte
	}{
		{"empty", []byte{}, []byte{}},
		{"single", []byte{0x01}, []byte{0x01}},
		{"multiple", []byte{0x01, 0x02, 0x03}, []byte{0x03, 0x02, 0x01}},
		{"even", []byte{0x01, 0x02, 0x03, 0x04}, []byte{0x04, 0x03, 0x02, 0x01}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := reverseBytes(tt.input)
			if len(result) != len(tt.expected) {
				t.Errorf("length mismatch: got %d, want %d", len(result), len(tt.expected))
				return
			}
			for i := range result {
				if result[i] != tt.expected[i] {
					t.Errorf("byte %d mismatch: got 0x%02X, want 0x%02X", i, result[i], tt.expected[i])
				}
			}
		})
	}
}

func TestStringToMeshBytes(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected []byte
	}{
		{"empty", "", make([]byte, 16)},
		{"short", "123", append([]byte{'1', '2', '3'}, make([]byte, 13)...)},
		{"exact", "1234567890123456", []byte("1234567890123456")},
		{"long", "12345678901234567890", []byte("1234567890123456")},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := StringToMeshBytes(tt.input)
			if len(result) != 16 {
				t.Errorf("length mismatch: got %d, want 16", len(result))
			}
			for i := 0; i < 16; i++ {
				if result[i] != tt.expected[i] {
					t.Errorf("byte %d mismatch: got 0x%02X, want 0x%02X", i, result[i], tt.expected[i])
				}
			}
		})
	}
}

func TestHexToBytes(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected []byte
		wantErr  bool
	}{
		{"empty", "", []byte{}, false},
		{"valid", "0102AB", []byte{0x01, 0x02, 0xAB}, false},
		{"uppercase", "AABB", []byte{0xAA, 0xBB}, false},
		{"lowercase", "aabb", []byte{0xAA, 0xBB}, false},
		{"odd length", "123", nil, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := HexToBytes(tt.input)
			if (err != nil) != tt.wantErr {
				t.Errorf("error mismatch: got %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !tt.wantErr {
				if len(result) != len(tt.expected) {
					t.Errorf("length mismatch: got %d, want %d", len(result), len(tt.expected))
					return
				}
				for i := range result {
					if result[i] != tt.expected[i] {
						t.Errorf("byte %d mismatch: got 0x%02X, want 0x%02X", i, result[i], tt.expected[i])
					}
				}
			}
		})
	}
}

func TestBytesToHex(t *testing.T) {
	tests := []struct {
		name     string
		input    []byte
		expected string
	}{
		{"empty", []byte{}, ""},
		{"single", []byte{0xAB}, "AB"},
		{"multiple", []byte{0x01, 0x02, 0xAB}, "0102AB"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := BytesToHex(tt.input)
			if result != tt.expected {
				t.Errorf("got %s, want %s", result, tt.expected)
			}
		})
	}
}

func TestBuildCommandPacket(t *testing.T) {
	seqNum := uint32(0x123456)
	destAddr := uint16(0x0001)
	opCode := byte(0xD0)
	params := []byte{0x01, 0x00, 0x00}

	packet := BuildCommandPacket(seqNum, destAddr, opCode, params)

	if len(packet) != 20 {
		t.Errorf("packet length: got %d, want 20", len(packet))
	}

	// 检查序列号
	if packet[0] != 0x56 || packet[1] != 0x34 || packet[2] != 0x12 {
		t.Errorf("seq num: got [%02X %02X %02X], want [56 34 12]", packet[0], packet[1], packet[2])
	}

	// 检查目标地址
	if packet[5] != 0x01 || packet[6] != 0x00 {
		t.Errorf("dest addr: got [%02X %02X], want [01 00]", packet[5], packet[6])
	}

	// 检查操作码
	if packet[7] != (opCode | 0xC0) {
		t.Errorf("opcode: got 0x%02X, want 0x%02X", packet[7], opCode|0xC0)
	}

	// 检查厂商ID
	if packet[8] != 0x11 || packet[9] != 0x02 {
		t.Errorf("vendor id: got [%02X %02X], want [11 02]", packet[8], packet[9])
	}

	// 检查参数
	if packet[10] != 0x01 || packet[11] != 0x00 || packet[12] != 0x00 {
		t.Errorf("params: got [%02X %02X %02X], want [01 00 00]", packet[10], packet[11], packet[12])
	}
}

func TestBuildOnOffCommand(t *testing.T) {
	// 开灯
	onPacket := BuildOnOffCommand(1, 0x01, true)
	if onPacket[10] != 0x01 {
		t.Errorf("on command: got 0x%02X, want 0x01", onPacket[10])
	}

	// 关灯
	offPacket := BuildOnOffCommand(1, 0x01, false)
	if offPacket[10] != 0x00 {
		t.Errorf("off command: got 0x%02X, want 0x00", offPacket[10])
	}
}

func TestBuildBrightnessCommand(t *testing.T) {
	packet := BuildBrightnessCommand(1, 0x01, 50)
	if packet[10] != 50 {
		t.Errorf("brightness: got %d, want 50", packet[10])
	}

	// 测试上限
	packet = BuildBrightnessCommand(1, 0x01, 150)
	if packet[10] != 100 {
		t.Errorf("brightness cap: got %d, want 100", packet[10])
	}
}

func TestBuildRGBCommand(t *testing.T) {
	packet := BuildRGBCommand(1, 0x01, 255, 128, 0)
	if packet[10] != 0x04 {
		t.Errorf("rgb mode: got 0x%02X, want 0x04", packet[10])
	}
	if packet[11] != 255 || packet[12] != 128 || packet[13] != 0 {
		t.Errorf("rgb values: got (%d, %d, %d), want (255, 128, 0)", packet[11], packet[12], packet[13])
	}
}

func TestBuildWhiteCommand(t *testing.T) {
	packet := BuildWhiteCommand(1, 0x01, 200)
	if packet[10] != 0x05 {
		t.Errorf("white mode: got 0x%02X, want 0x05", packet[10])
	}
	if packet[11] != 200 {
		t.Errorf("white value: got %d, want 200", packet[11])
	}
}

func TestBuildPairEncRequest(t *testing.T) {
	meshName := StringToMeshBytes("telink_mesh1")
	meshPass := StringToMeshBytes("123")

	req, random, err := BuildPairEncRequest(meshName, meshPass)
	if err != nil {
		t.Fatalf("BuildPairEncRequest failed: %v", err)
	}

	if len(req) != 17 {
		t.Errorf("request length: got %d, want 17", len(req))
	}

	if req[0] != OpPairEncReq {
		t.Errorf("opcode: got 0x%02X, want 0x%02X", req[0], OpPairEncReq)
	}

	if len(random) != 8 {
		t.Errorf("random length: got %d, want 8", len(random))
	}

	// 验证随机数被包含在请求中
	for i := 0; i < 8; i++ {
		if req[1+i] != random[i] {
			t.Errorf("random byte %d: got 0x%02X, want 0x%02X", i, req[1+i], random[i])
		}
	}
}

func TestGenerateSessionKey(t *testing.T) {
	meshName := StringToMeshBytes("telink_mesh1")
	meshPass := StringToMeshBytes("123")
	randomA := []byte{0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08}
	randomB := []byte{0x11, 0x12, 0x13, 0x14, 0x15, 0x16, 0x17, 0x18}

	key, err := generateSessionKey(meshName, meshPass, randomA, randomB)
	if err != nil {
		t.Fatalf("generateSessionKey failed: %v", err)
	}

	if len(key) != 16 {
		t.Errorf("key length: got %d, want 16", len(key))
	}
}

func TestEncryptDecryptCommand(t *testing.T) {
	sessionKey := make([]byte, 16)
	for i := range sessionKey {
		sessionKey[i] = byte(i)
	}

	macAddr := []byte{0xAA, 0xBB, 0xCC, 0xDD, 0xEE, 0xFF}
	seqNum := uint32(1)

	// 构建原始数据
	data := BuildCommandPacket(seqNum, 0x01, OpCtrlOnOff, []byte{0x01, 0x00, 0x00})

	// 加密
	encrypted, err := encryptCommand(sessionKey, macAddr, seqNum, data)
	if err != nil {
		t.Fatalf("encryptCommand failed: %v", err)
	}

	if len(encrypted) != 20 {
		t.Errorf("encrypted length: got %d, want 20", len(encrypted))
	}
}

func TestCRC16(t *testing.T) {
	tests := []struct {
		name     string
		input    []byte
		expected uint16
	}{
		{"empty", []byte{}, 0xFFFF},
		{"single zero", []byte{0x00}, 0x40BF},
		{"single one", []byte{0x01}, 0x807E},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := CRC16(tt.input)
			if result != tt.expected {
				t.Errorf("got 0x%04X, want 0x%04X", result, tt.expected)
			}
		})
	}
}

func TestSession(t *testing.T) {
	s := NewSession()

	if s.IsConnected() {
		t.Error("new session should not be connected")
	}

	key := make([]byte, 16)
	s.SetKey(key)

	if !s.IsConnected() {
		t.Error("session should be connected after SetKey")
	}

	s.Disconnect()

	if s.IsConnected() {
		t.Error("session should not be connected after Disconnect")
	}
}

func TestNewSessionUsesRandomSequenceStart(t *testing.T) {
	seen := make(map[uint32]bool)
	for i := 0; i < 16; i++ {
		seq := NewSession().SeqNum
		if seq < 1 || seq >= 0xFFFFFF {
			t.Fatalf("initial sequence %d outside APK range 1..0xFFFFFE", seq)
		}
		seen[seq] = true
	}
	if len(seen) == 1 {
		t.Fatal("initial sequence is fixed; APK randomizes it to avoid replay filtering")
	}
}

func TestDefaultMeshConfig(t *testing.T) {
	config := DefaultMeshConfig()

	if config.MeshID != VendorID {
		t.Errorf("mesh id: got 0x%04X, want 0x%04X", config.MeshID, VendorID)
	}

	if config.Name != "telink_mesh1" {
		t.Errorf("mesh name: got %s, want telink_mesh1", config.Name)
	}

	if config.Password != "123" {
		t.Errorf("mesh password: got %s, want 123", config.Password)
	}

	if len(config.LTK) != 16 {
		t.Errorf("LTK length: got %d, want 16", len(config.LTK))
	}
}

func TestValidateMeshConfig(t *testing.T) {
	// 有效配置
	valid := DefaultMeshConfig()
	if err := ValidateMeshConfig(valid); err != nil {
		t.Errorf("valid config failed: %v", err)
	}

	// 无效配置 - 名称过长
	invalid := &MeshConfig{
		Name:     "12345678901234567",
		Password: "123",
		LTK:      DefaultLTK,
	}
	if err := ValidateMeshConfig(invalid); err == nil {
		t.Error("invalid config (long name) should fail")
	}

	// 无效配置 - LTK长度错误
	invalid2 := &MeshConfig{
		Name:     "test",
		Password: "123",
		LTK:      []byte{0x01, 0x02},
	}
	if err := ValidateMeshConfig(invalid2); err == nil {
		t.Error("invalid config (short LTK) should fail")
	}

	withoutLTK := &MeshConfig{Name: "test", Password: "123"}
	if err := ValidateMeshConfig(withoutLTK); err != nil {
		t.Errorf("optional LTK rejected: %v", err)
	}

	if got := valid.String(); strings.Contains(got, valid.Name) || strings.Contains(got, valid.Password) {
		t.Fatalf("MeshConfig.String leaked credentials: %s", got)
	}
}

func TestParseStatusResponseUsesBinaryPowerState(t *testing.T) {
	// Real 0x0F device response while on: the response bytes are channel
	// power values, not brightness/RGB values.
	data := make([]byte, 20)
	data[7] = OpCtrlStatusRsp | 0xC0
	for i := 10; i < 16; i++ {
		data[i] = 0xFF
	}

	status, err := ParseStatusResponse(data)
	if err != nil {
		t.Fatalf("ParseStatusResponse failed: %v", err)
	}
	if !status.Online || !status.IsOn {
		t.Fatalf("got online=%v on=%v, want both true", status.Online, status.IsOn)
	}
	if status.BrightnessKnown {
		t.Fatal("0xDB channel response must not be reported as brightness")
	}
}

func TestParseStatusResponseOff(t *testing.T) {
	data := make([]byte, 20)
	data[7] = OpCtrlStatusRsp | 0xC0

	status, err := ParseStatusResponse(data)
	if err != nil {
		t.Fatalf("ParseStatusResponse failed: %v", err)
	}
	if !status.Online || status.IsOn {
		t.Fatalf("got online=%v on=%v, want online=true on=false", status.Online, status.IsOn)
	}
}

func TestParseOnlineStatusReport(t *testing.T) {
	// Captured from a compatible 0x0F lamp at 30% brightness.
	data := []byte{0xA0, 0xBB, 0xDE, 0x00, 0x00, 0x56, 0x22, 0xDC, 0x11, 0x02,
		0x01, 0x91, 0x1E, 0x40, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00}

	status, err := ParseOnlineStatusReport(data, 0x01)
	if err != nil {
		t.Fatalf("ParseOnlineStatusReport failed: %v", err)
	}
	if !status.Online || !status.IsOn || !status.BrightnessKnown || status.Brightness != 30 {
		t.Fatalf("unexpected status: %+v", status)
	}
}

func TestParseOnlineStatusReportRejectsMissingDevice(t *testing.T) {
	data := make([]byte, 20)
	data[7] = OpCtrlOnlineStatus | 0xC0
	if _, err := ParseOnlineStatusReport(data, 0x01); err == nil {
		t.Fatal("expected missing device error")
	}
}

func TestPublishStatusNotification(t *testing.T) {
	controller := &BLEController{
		deviceInfo: &DeviceInfo{MeshAddress: 0x01},
		statusCh:   make(chan *LightStatus, 1),
	}
	data := []byte{0xA0, 0xBB, 0xDE, 0x00, 0x00, 0x56, 0x22, 0xDC, 0x11, 0x02,
		0x01, 0x91, 0x1E, 0x40, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00}

	controller.publishStatusNotification(data)
	select {
	case status := <-controller.statusCh:
		if status.Brightness != 30 || !status.IsOn {
			t.Fatalf("unexpected status: %+v", status)
		}
	default:
		t.Fatal("status was not published")
	}
}

func TestBuildSetMeshPacket(t *testing.T) {
	sessionKey := make([]byte, 16)
	data := StringToMeshBytes("test")

	packet, err := BuildSetMeshPacket(sessionKey, OpPairNetName, data)
	if err != nil {
		t.Fatalf("BuildSetMeshPacket failed: %v", err)
	}

	if len(packet) != 17 {
		t.Errorf("packet length: got %d, want 17", len(packet))
	}

	if packet[0] != OpPairNetName {
		t.Errorf("opcode: got 0x%02X, want 0x%02X", packet[0], OpPairNetName)
	}
}

func TestGeneratePairConfirm(t *testing.T) {
	sessionKey := make([]byte, 16)
	ltk := DefaultLTK
	newName := StringToMeshBytes("newname")
	newPass := StringToMeshBytes("newpass")

	confirm, err := GeneratePairConfirm(sessionKey, ltk, newName, newPass)
	if err != nil {
		t.Fatalf("GeneratePairConfirm failed: %v", err)
	}

	if len(confirm) != 16 {
		t.Errorf("confirm length: got %d, want 16", len(confirm))
	}
}

func TestVerifyPairConfirm(t *testing.T) {
	sessionKey := make([]byte, 16)
	ltk := DefaultLTK
	newName := StringToMeshBytes("newname")
	newPass := StringToMeshBytes("newpass")

	confirm, err := GeneratePairConfirm(sessionKey, ltk, newName, newPass)
	if err != nil {
		t.Fatalf("GeneratePairConfirm failed: %v", err)
	}

	// 验证确认数据
	confirmData := make([]byte, 16)
	for i := 0; i < 16; i++ {
		confirmData[i] = ltk[i] ^ newName[i] ^ newPass[i]
	}

	if !VerifyPairConfirm(sessionKey, confirmData, confirm) {
		t.Error("VerifyPairConfirm should return true")
	}
}

func TestBuildOTAPacket(t *testing.T) {
	index := 5
	data := []byte{0x01, 0x02, 0x03, 0x04}

	packet := BuildOTAPacket(index, data)

	// 长度 = 2(索引) + 4(数据) + 2(CRC)
	expectedLen := 2 + len(data) + 2
	if len(packet) != expectedLen {
		t.Errorf("packet length: got %d, want %d", len(packet), expectedLen)
	}

	// 检查索引
	if packet[0] != 0x05 || packet[1] != 0x00 {
		t.Errorf("index: got [%02X %02X], want [05 00]", packet[0], packet[1])
	}

	// 检查数据
	for i := 0; i < len(data); i++ {
		if packet[2+i] != data[i] {
			t.Errorf("data byte %d: got 0x%02X, want 0x%02X", i, packet[2+i], data[i])
		}
	}
}

func TestLightStatusString(t *testing.T) {
	status := &LightStatus{
		IsOn:       true,
		Brightness: 75,
		Red:        255,
		Green:      128,
		Blue:       64,
		White:      200,
	}

	str := status.String()
	if str == "" {
		t.Error("String() should not return empty")
	}
}

func TestMeshConfigString(t *testing.T) {
	config := DefaultMeshConfig()
	str := config.String()
	if str == "" {
		t.Error("String() should not return empty")
	}
}

func TestPowerParamsControlType0F(t *testing.T) {
	tests := []struct {
		name string
		on   bool
		want []byte
	}{
		{"on", true, []byte{0x0F, 0x01, 0xFF, 0, 0, 0, 0, 0x03, 0}},
		{"off", false, []byte{0x0F, 0x01, 0x00, 0, 0, 0, 0, 0x03, 0}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := buildPowerParams(0x0F, tt.on)
			if !bytes.Equal(got, tt.want) {
				t.Fatalf("got % X, want % X", got, tt.want)
			}
		})
	}
}

func TestBuildPowerCommandUsesWriteWithoutResponse(t *testing.T) {
	cmd := buildPowerCommand(0x0F, false)
	if !cmd.NoRsp {
		t.Fatal("power command must use GATT write without response like the APK")
	}
	if cmd.OpCode != OpCtrlOnOff {
		t.Fatalf("opcode got 0x%02X, want 0x%02X", cmd.OpCode, OpCtrlOnOff)
	}
	want := []byte{0x0F, 0x01, 0x00, 0, 0, 0, 0, 0x03, 0}
	if !bytes.Equal(cmd.Params, want) {
		t.Fatalf("params got % X, want % X", cmd.Params, want)
	}
}

func TestBuildDimLevelCommandMatchesAPK(t *testing.T) {
	cmd := buildDimLevelCommand(0x0F, 50)
	if !cmd.NoRsp {
		t.Fatal("brightness command must use GATT write without response")
	}
	if cmd.OpCode != OpCtrlSetRGB {
		t.Fatalf("opcode got 0x%02X, want APK warm-level opcode 0x%02X", cmd.OpCode, OpCtrlSetRGB)
	}
	// APK: CMDMgr.l(level, controlType, 0.2f, 0.0f).
	want := []byte{0x0F, 0x61, 0x80, 0, 0, 0, 0, 0x02, 0}
	if !bytes.Equal(cmd.Params, want) {
		t.Fatalf("params got % X, want % X", cmd.Params, want)
	}
}

func TestDeviceInfoString(t *testing.T) {
	info := &DeviceInfo{
		Name:        "test light",
		MAC:         "AA:BB:CC:DD:EE:FF",
		MeshAddress: 0x01,
		DeviceType:  0x80d1,
	}

	str := info.String()
	if str == "" {
		t.Error("String() should not return empty")
	}
}
