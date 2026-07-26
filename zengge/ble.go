package zengge

import (
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
)

const (
	bluezService = "org.bluez"
	adapterPath  = dbus.ObjectPath("/org/bluez/hci0")
	deviceIface  = "org.bluez.Device1"
	gattIface    = "org.bluez.GattCharacteristic1"
	propsIface   = "org.freedesktop.DBus.Properties"
)

type managedObjects map[dbus.ObjectPath]map[string]map[string]dbus.Variant

// BLEController controls a Telink Mesh node through BlueZ D-Bus.
type BLEController struct {
	conn       *dbus.Conn
	devicePath dbus.ObjectPath
	pairPath   dbus.ObjectPath
	cmdPath    dbus.ObjectPath
	notifyPath dbus.ObjectPath
	otaPath    dbus.ObjectPath

	session    *Session
	meshConfig *MeshConfig
	deviceInfo *DeviceInfo

	mu            sync.RWMutex
	opMu          sync.Mutex
	queryMu       sync.Mutex
	callbackMu    sync.Mutex
	callbackQueue []func()
	callbackRun   bool
	connected     bool
	scanning      bool
	signalCh      chan *dbus.Signal
	signalDone    chan struct{}
	signalMatches []string
	statusCh      chan *LightStatus

	OnConnect    func()
	OnDisconnect func(error)
	OnNotify     func([]byte)
	OnError      func(error)

	connectedProbe func() (bool, error)
}

func NewBLEController(meshConfig *MeshConfig, deviceInfo *DeviceInfo) (*BLEController, error) {
	if err := ValidateMeshConfig(meshConfig); err != nil {
		return nil, err
	}
	if deviceInfo == nil {
		return nil, errors.New("device info is nil")
	}
	if _, err := parseMAC(deviceInfo.MAC); err != nil {
		return nil, err
	}
	conn, err := dbus.ConnectSystemBus()
	if err != nil {
		return nil, fmt.Errorf("connect to BlueZ D-Bus: %w", err)
	}
	return &BLEController{
		conn:       conn,
		session:    NewSession(),
		meshConfig: meshConfig,
		deviceInfo: deviceInfo,
		statusCh:   make(chan *LightStatus, 4),
	}, nil
}

func (c *BLEController) getManagedObjects() (managedObjects, error) {
	var objects managedObjects
	call := c.conn.Object(bluezService, "/").Call("org.freedesktop.DBus.ObjectManager.GetManagedObjects", 0)
	if call.Err != nil {
		return nil, call.Err
	}
	if err := call.Store(&objects); err != nil {
		return nil, err
	}
	return objects, nil
}

func (c *BLEController) findDevice() (dbus.ObjectPath, error) {
	objects, err := c.getManagedObjects()
	if err != nil {
		return "", err
	}
	for path, ifaces := range objects {
		props, ok := ifaces[deviceIface]
		if !ok {
			continue
		}
		v, ok := props["Address"]
		if ok && strings.EqualFold(v.Value().(string), c.deviceInfo.MAC) {
			return path, nil
		}
	}
	return "", nil
}

// Scan discovers and caches the configured device. It does not leave discovery running.
func (c *BLEController) Scan(timeout time.Duration) error {
	c.mu.Lock()
	if c.scanning {
		c.mu.Unlock()
		return errors.New("already scanning")
	}
	c.scanning = true
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		c.scanning = false
		c.mu.Unlock()
	}()

	adapter := c.conn.Object(bluezService, adapterPath)
	if call := adapter.Call("org.bluez.Adapter1.StartDiscovery", 0); call.Err != nil && !strings.Contains(call.Err.Error(), "InProgress") {
		return fmt.Errorf("start discovery: %w", call.Err)
	}
	defer adapter.Call("org.bluez.Adapter1.StopDiscovery", 0)

	// BlueZ keeps old Device1 objects cached. Wait for a fresh advertising cycle
	// before accepting the cached path as currently reachable.
	freshAt := time.Now().Add(time.Second)
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if time.Now().Before(freshAt) {
			time.Sleep(100 * time.Millisecond)
			continue
		}
		path, err := c.findDevice()
		if err != nil {
			return err
		}
		if path != "" {
			c.devicePath = path
			return nil
		}
		time.Sleep(250 * time.Millisecond)
	}
	return ErrTimeout
}

func (c *BLEController) getBoolProperty(path dbus.ObjectPath, iface, name string) (bool, error) {
	var value dbus.Variant
	call := c.conn.Object(bluezService, path).Call(propsIface+".Get", 0, iface, name)
	if call.Err != nil {
		return false, call.Err
	}
	if err := call.Store(&value); err != nil {
		return false, err
	}
	v, ok := value.Value().(bool)
	if !ok {
		return false, fmt.Errorf("property %s is not boolean", name)
	}
	return v, nil
}

func (c *BLEController) discoverCharacteristics(timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		resolved, err := c.getBoolProperty(c.devicePath, deviceIface, "ServicesResolved")
		if err == nil && resolved {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	objects, err := c.getManagedObjects()
	if err != nil {
		return err
	}
	prefix := string(c.devicePath) + "/"
	for path, ifaces := range objects {
		if !strings.HasPrefix(string(path), prefix) {
			continue
		}
		props, ok := ifaces[gattIface]
		if !ok {
			continue
		}
		v, ok := props["UUID"]
		if !ok {
			continue
		}
		uuid := v.Value().(string)
		switch {
		case strings.EqualFold(uuid, PairCharUUID):
			c.pairPath = path
		case strings.EqualFold(uuid, CommandCharUUID):
			c.cmdPath = path
		case strings.EqualFold(uuid, NotifyCharUUID):
			c.notifyPath = path
		case strings.EqualFold(uuid, OTACharUUID):
			c.otaPath = path
		}
	}
	if c.pairPath == "" || c.cmdPath == "" || c.notifyPath == "" {
		return errors.New("required Telink GATT characteristics not found")
	}
	return nil
}

func (c *BLEController) writeChar(path dbus.ObjectPath, value []byte, response bool) error {
	writeType := "command"
	if response {
		writeType = "request"
	}
	opts := map[string]dbus.Variant{"type": dbus.MakeVariant(writeType)}
	return c.conn.Object(bluezService, path).Call(gattIface+".WriteValue", 0, value, opts).Err
}

func (c *BLEController) readChar(path dbus.ObjectPath) ([]byte, error) {
	var value []byte
	call := c.conn.Object(bluezService, path).Call(gattIface+".ReadValue", 0, map[string]dbus.Variant{})
	if call.Err != nil {
		return nil, call.Err
	}
	return value, call.Store(&value)
}

func (c *BLEController) startNotifications() error {
	if call := c.conn.Object(bluezService, c.notifyPath).Call(gattIface+".StartNotify", 0); call.Err != nil {
		return call.Err
	}
	ch := make(chan *dbus.Signal, 16)
	done := make(chan struct{})
	c.conn.Signal(ch)
	matches := []string{
		fmt.Sprintf("type='signal',sender='org.bluez',interface='%s',member='PropertiesChanged',path='%s'", propsIface, c.notifyPath),
		fmt.Sprintf("type='signal',sender='org.bluez',interface='%s',member='PropertiesChanged',path='%s'", propsIface, c.devicePath),
	}
	for _, match := range matches {
		if call := c.conn.BusObject().Call("org.freedesktop.DBus.AddMatch", 0, match); call.Err != nil {
			for _, added := range matches {
				if added == match {
					break
				}
				_ = c.conn.BusObject().Call("org.freedesktop.DBus.RemoveMatch", 0, added).Err
			}
			c.conn.RemoveSignal(ch)
			_ = c.conn.Object(bluezService, c.notifyPath).Call(gattIface+".StopNotify", 0).Err
			return call.Err
		}
	}
	c.mu.Lock()
	c.signalCh = ch
	c.signalDone = done
	c.signalMatches = matches
	c.mu.Unlock()
	go func() {
		for {
			select {
			case <-done:
				return
			case sig := <-ch:
				if sig == nil || len(sig.Body) < 2 {
					continue
				}
				changed, ok := sig.Body[1].(map[string]dbus.Variant)
				if !ok {
					continue
				}
				if sig.Path == c.devicePath {
					if v, ok := changed["Connected"]; ok {
						if connected, ok := v.Value().(bool); ok && !connected {
							if c.handleRemoteDisconnect(errors.New("BlueZ reported remote disconnect")) {
								return
							}
							continue
						}
					}
					continue
				}
				if sig.Path != c.notifyPath {
					continue
				}
				if v, ok := changed["Value"]; ok {
					if data, ok := v.Value().([]byte); ok && len(data) > 1 {
						c.handleNotification(data)
					}
				}
			}
		}
	}()
	return nil
}

func (c *BLEController) currentDeviceConnected() (bool, error) {
	if c.connectedProbe != nil {
		return c.connectedProbe()
	}
	return c.getBoolProperty(c.devicePath, deviceIface, "Connected")
}

func (c *BLEController) queueCallback(callback func()) {
	if callback == nil {
		return
	}
	c.callbackMu.Lock()
	c.callbackQueue = append(c.callbackQueue, callback)
	if c.callbackRun {
		c.callbackMu.Unlock()
		return
	}
	c.callbackRun = true
	c.callbackMu.Unlock()
	go c.runCallbacks()
}

func (c *BLEController) runCallbacks() {
	for {
		c.callbackMu.Lock()
		if len(c.callbackQueue) == 0 {
			c.callbackRun = false
			c.callbackMu.Unlock()
			return
		}
		callback := c.callbackQueue[0]
		c.callbackQueue = c.callbackQueue[1:]
		c.callbackMu.Unlock()
		func() {
			defer func() {
				if recovered := recover(); recovered != nil {
					log.Printf("zengge: lifecycle callback panic: %v", recovered)
				}
			}()
			callback()
		}()
	}
}

func (c *BLEController) stopNotifications() {
	c.mu.Lock()
	ch := c.signalCh
	done := c.signalDone
	matches := c.signalMatches
	c.signalCh = nil
	c.signalDone = nil
	c.signalMatches = nil
	notifyPath := c.notifyPath
	c.mu.Unlock()

	if ch != nil {
		c.conn.RemoveSignal(ch)
	}
	if done != nil {
		close(done)
	}
	for _, match := range matches {
		_ = c.conn.BusObject().Call("org.freedesktop.DBus.RemoveMatch", 0, match).Err
	}
	if notifyPath != "" {
		_ = c.conn.Object(bluezService, notifyPath).Call(gattIface+".StopNotify", 0).Err
	}
}

func (c *BLEController) clearConnected() (bool, func(error)) {
	c.mu.Lock()
	wasConnected := c.connected
	c.connected = false
	callback := c.OnDisconnect
	c.mu.Unlock()
	c.session.Disconnect()
	return wasConnected, callback
}

func (c *BLEController) handleRemoteDisconnect(err error) bool {
	c.opMu.Lock()
	if connected, checkErr := c.currentDeviceConnected(); checkErr == nil && connected {
		c.opMu.Unlock()
		return false
	}
	c.stopNotifications()
	wasConnected, callback := c.clearConnected()
	if wasConnected && callback != nil {
		c.queueCallback(func() { callback(err) })
	}
	c.opMu.Unlock()
	return true
}

// Connect establishes GATT, authenticates with the mesh credentials, and enables notifications.
func (c *BLEController) Connect() error {
	c.opMu.Lock()
	err := c.connectLocked()
	if err == nil {
		c.mu.RLock()
		callback := c.OnConnect
		c.mu.RUnlock()
		if callback != nil {
			c.queueCallback(callback)
		}
	}
	c.opMu.Unlock()
	return err
}

func (c *BLEController) connectLocked() error {
	c.mu.RLock()
	alreadyConnected := c.connected
	c.mu.RUnlock()
	if alreadyConnected {
		return errors.New("already connected")
	}
	if c.devicePath == "" {
		return errors.New("no device found, please scan first")
	}

	dev := c.conn.Object(bluezService, c.devicePath)
	if call := dev.Call(deviceIface+".Connect", 0); call.Err != nil && !strings.Contains(call.Err.Error(), "AlreadyConnected") {
		return fmt.Errorf("connect device: %w", call.Err)
	}
	connected := false
	defer func() {
		if !connected {
			c.stopNotifications()
			c.session.Disconnect()
			_ = dev.Call(deviceIface+".Disconnect", 0).Err
		}
	}()
	if err := c.discoverCharacteristics(10 * time.Second); err != nil {
		return err
	}
	if err := c.startNotifications(); err != nil {
		return fmt.Errorf("start notifications: %w", err)
	}
	if err := c.pair(); err != nil {
		return fmt.Errorf("pairing failed: %w", err)
	}
	bluezConnected, err := c.currentDeviceConnected()
	if err != nil {
		return fmt.Errorf("verify BlueZ connection: %w", err)
	}
	if !bluezConnected {
		return errors.New("device disconnected during authentication")
	}
	if _, ok := c.session.KeyCopy(); !ok {
		return errors.New("authenticated session was lost during connection")
	}

	c.mu.Lock()
	c.connected = true
	c.mu.Unlock()
	connected = true
	return nil
}

func (c *BLEController) pair() error {
	meshName := c.meshConfig.GetMeshNameBytes()
	meshPass := c.meshConfig.GetMeshPassBytes()
	req, randomA, err := BuildPairEncRequest(meshName, meshPass)
	if err != nil {
		return err
	}
	if err := c.writeChar(c.pairPath, req, true); err != nil {
		return err
	}
	if err := c.writeChar(c.notifyPath, []byte{1}, true); err != nil {
		return err
	}
	rsp, err := c.readChar(c.pairPath)
	if err != nil {
		return err
	}
	if len(rsp) == 1 && rsp[0] == OpPairEncFail {
		return errors.New("mesh name or password rejected")
	}
	if err := verifyPairResponse(meshName, meshPass, rsp); err != nil {
		return err
	}
	key, err := generateSessionKey(meshName, meshPass, randomA, rsp[1:9])
	if err != nil {
		return err
	}
	c.session.SetKey(key)
	return nil
}

func (c *BLEController) Disconnect() error {
	c.opMu.Lock()
	wasConnected, callback := c.clearConnected()
	c.stopNotifications()
	var disconnectErr error
	if c.devicePath != "" {
		disconnectErr = c.conn.Object(bluezService, c.devicePath).Call(deviceIface+".Disconnect", 0).Err
	}
	if wasConnected && callback != nil {
		c.queueCallback(func() { callback(nil) })
	}
	c.opMu.Unlock()
	return disconnectErr
}

func (c *BLEController) IsConnected() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.connected && c.session.IsConnected()
}

func (c *BLEController) SendCommand(cmd *Command) error {
	c.opMu.Lock()
	defer c.opMu.Unlock()
	if !c.IsConnected() {
		return ErrNotConnected
	}
	key, ok := c.session.KeyCopy()
	if !ok {
		return ErrNotConnected
	}
	seq := c.session.NextSeq()
	packet := BuildCommandPacket(seq, c.deviceInfo.MeshAddress, cmd.OpCode, cmd.Params)
	mac, err := parseMAC(c.deviceInfo.MAC)
	if err != nil {
		return err
	}
	encrypted, err := encryptCommand(key, mac, seq, packet)
	if err != nil {
		return err
	}
	return c.writeChar(c.cmdPath, encrypted, !cmd.NoRsp)
}

func buildPowerParams(controlType uint8, on bool) []byte {
	power := byte(0)
	if on {
		power = 0xFF
	}
	// Matches CMDMgr.k(on, controlType, 0.3f, 0):
	// controlType, subcommand, power, reserved(2), delay(2), fade(2).
	return []byte{controlType, 0x01, power, 0x00, 0x00, 0x00, 0x00, 0x03, 0x00}
}

func buildPowerCommand(controlType uint8, on bool) *Command {
	// The APK calls LightAdapter.Q(..., true, ...), which LightController.k0
	// maps to WRITE_NO_RESPONSE. Some firmwares accept a write request at the
	// GATT layer but silently ignore the encrypted mesh command.
	return &Command{
		OpCode: OpCtrlOnOff,
		Params: buildPowerParams(controlType, on),
		NoRsp:  true,
	}
}

func (c *BLEController) TurnOn() error {
	return c.SendCommand(buildPowerCommand(c.deviceInfo.ControlType, true))
}

func (c *BLEController) TurnOff() error {
	return c.SendCommand(buildPowerCommand(c.deviceInfo.ControlType, false))
}

func buildDimLevelCommand(controlType, brightness uint8) *Command {
	if brightness > 100 {
		brightness = 100
	}
	// FragmentWarm converts its 0..1 slider to 0..255, then calls
	// CommandPackageWarmColor -> CMDMgr.l(level, controlType, 0.2f, 0.0f).
	level := byte((uint16(brightness)*255 + 50) / 100)
	return &Command{
		OpCode: OpCtrlSetRGB,
		Params: []byte{controlType, 0x61, level, 0, 0, 0, 0, 0x02, 0},
		NoRsp:  true,
	}
}

func (c *BLEController) SetBrightness(brightness uint8) error {
	return c.SendCommand(buildDimLevelCommand(c.deviceInfo.ControlType, brightness))
}

// SetRGB uses the dedicated 0xE2 color opcode used by Telink-compatible lights.
func (c *BLEController) SetRGB(r, g, b uint8) error {
	return c.SendCommand(&Command{OpCode: OpCtrlSetRGB, Params: []byte{4, r, g, b}})
}

func (c *BLEController) SetWhite(white uint8) error {
	return c.SendCommand(&Command{OpCode: 0xF1, Params: []byte{white}})
}

func (c *BLEController) SetColorTemperature(ct uint8) error {
	if ct > 127 {
		ct = 127
	}
	return c.SendCommand(&Command{OpCode: 0xF0, Params: []byte{ct}})
}

func (c *BLEController) QueryStatus() (*LightStatus, error) {
	c.queryMu.Lock()
	defer c.queryMu.Unlock()
	// Discard responses left by an earlier query before sending a new one.
	for {
		select {
		case <-c.statusCh:
			continue
		default:
			goto drained
		}
	}

drained:
	if err := c.SendCommand(&Command{OpCode: OpCtrlStatusQuery}); err != nil {
		return nil, err
	}
	select {
	case status := <-c.statusCh:
		return status, nil
	case <-time.After(3 * time.Second):
		return nil, fmt.Errorf("status query: %w", ErrTimeout)
	}
}

func (c *BLEController) publishStatusNotification(data []byte) {
	if c.statusCh == nil || c.deviceInfo == nil {
		return
	}
	status, err := ParseOnlineStatusReport(data, c.deviceInfo.MeshAddress)
	if err != nil {
		status, err = ParseStatusResponse(data)
	}
	if err != nil {
		return
	}
	select {
	case c.statusCh <- status:
	default:
	}
}

func (c *BLEController) handleNotification(data []byte) {
	key, ok := c.session.KeyCopy()
	if len(data) < 8 || !ok {
		return
	}
	mac, err := parseMAC(c.deviceInfo.MAC)
	if err == nil {
		var decoded []byte
		decoded, err = decryptNotification(key, mac, data)
		if err == nil {
			c.publishStatusNotification(decoded)
			if c.OnNotify != nil {
				c.OnNotify(decoded)
			}
			return
		}
	}
	if err != nil && c.OnError != nil {
		c.OnError(err)
	}
}

// SetMesh is intentionally disabled until the vendor confirmation and rollback
// sequence is fully implemented. A partial mesh update can make a device unreachable.
func (c *BLEController) SetMesh(newName, newPass string, newLTK []byte) error {
	return errors.New("SetMesh is not supported: confirmation and rollback are not implemented")
}

func (c *BLEController) SetDeviceAddress(addr uint16) error {
	return c.SendCommand(&Command{OpCode: OpCtrlSetAddress, Params: []byte{byte(addr), byte(addr >> 8)}})
}

func (c *BLEController) KickOut() error {
	return c.SendCommand(&Command{OpCode: OpCtrlKickOut, Params: []byte{0}})
}

func (c *BLEController) Close() error {
	_ = c.Disconnect()
	if c.conn != nil {
		return c.conn.Close()
	}
	return nil
}
