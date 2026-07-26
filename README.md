# zengge-go

Go SDK and CLI for local control of **Zengge**, **HaoDeng (好灯)** and compatible **Telink BLE Mesh** lights through BlueZ D-Bus.

> This is an independent protocol implementation based on interoperability research. It is not affiliated with Zengge, HaoDeng or Telink.

## Features

- BlueZ D-Bus discovery, GATT connection and notification handling
- Telink encrypted pairing and session-key derivation
- Random 24-bit per-session sequence numbers to avoid replay filtering
- GATT write-without-response control matching companion-app behavior
- Power, brightness, RGB, white, color temperature and status operations
- Reusable Go package plus a standalone CLI

## Requirements

- Linux with BlueZ
- Go 1.21+
- Access to the system D-Bus and Bluetooth adapter
- Mesh name/key, password and target MAC from your own device; a 16-byte LTK is optional for normal control

## Build

```bash
go build -o zengge-cli ./cmd/zengge-cli
```

## CLI

Keep credentials in environment variables so they do not appear in process arguments:

```bash
export ZENGGE_MESH_NAME='<mesh-name-or-key>'
export ZENGGE_MESH_PASS='<mesh-password>'
export ZENGGE_DEVICE_MAC='AA:BB:CC:DD:EE:FF'
# Optional for normal power/brightness control:
export ZENGGE_MESH_LTK='<16-byte-ltk>'

./zengge-cli -timeout 30s -cmd on
./zengge-cli -timeout 30s -cmd off
./zengge-cli -timeout 30s -cmd bright -bright 30
./zengge-cli -timeout 30s -cmd status
```

Mesh credentials are intentionally not accepted as command-line flags because argv and shell history are not secret stores.

Additional device-specific options:

```text
-addr          Mesh address (default 0x01)
-type          Product ID
-control-type  Firmware control family (default 0x0F)
```

## Package usage

```go
mesh := &zengge.MeshConfig{
    MeshID:   0x1102,
    Name:     os.Getenv("ZENGGE_MESH_NAME"),
    Password: os.Getenv("ZENGGE_MESH_PASS"),
    LTK:      []byte(os.Getenv("ZENGGE_MESH_LTK")),
}
device := &zengge.DeviceInfo{
    Name:        "light",
    MAC:         os.Getenv("ZENGGE_DEVICE_MAC"),
    MeshAddress: 0x01,
    ControlType: 0x0F,
}

controller, err := zengge.NewBLEController(mesh, device)
if err != nil { panic(err) }
defer controller.Close()

if err := controller.Scan(30 * time.Second); err != nil { panic(err) }
if err := controller.Connect(); err != nil { panic(err) }
if err := controller.TurnOn(); err != nil { panic(err) }
if err := controller.SetBrightness(30); err != nil { panic(err) }
```

`SetMesh` is intentionally disabled until the vendor confirmation and rollback sequence is fully implemented; partial mesh updates can make a device unreachable.

## Protocol notes

The implementation uses the Telink UUID family `00010203-0405-0607-0809-0a0b0c0d19xx`, encrypted pairing (`0x0C`/`0x0D`), a derived AES session key and authenticated 20-byte mesh command packets. See source comments and tests for byte-level details.

A successful GATT write only proves transport acceptance. For actuators, verify decoded status and the physical result.

## Test

```bash
go test ./...
go vet ./...
```

## License

MIT
