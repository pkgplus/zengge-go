package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/pkgplus/zengge-go/zengge"
)

type cliOptions struct {
	meshID      uint
	deviceAddr  uint
	deviceType  uint
	controlType uint
	command     string
	brightness  uint
	red         uint
	green       uint
	blue        uint
	white       uint
	ct          uint
	timeout     time.Duration
}

func env(key string) string { return os.Getenv(key) }

func parseOptions() cliOptions {
	var opts cliOptions
	flag.UintVar(&opts.meshID, "mesh-id", 0x1102, "Mesh ID")
	flag.UintVar(&opts.deviceAddr, "addr", 0x01, "Device mesh address")
	flag.UintVar(&opts.deviceType, "type", 0x80d1, "Device product ID")
	flag.UintVar(&opts.controlType, "control-type", 0x0f, "Firmware control type")
	flag.StringVar(&opts.command, "cmd", "", "Command: on, off, bright, rgb, white, ct, status")
	flag.UintVar(&opts.brightness, "bright", 50, "Brightness (0-100)")
	flag.UintVar(&opts.red, "r", 255, "Red (0-255)")
	flag.UintVar(&opts.green, "g", 255, "Green (0-255)")
	flag.UintVar(&opts.blue, "b", 255, "Blue (0-255)")
	flag.UintVar(&opts.white, "w", 255, "White (0-255)")
	flag.UintVar(&opts.ct, "ct", 50, "Color temperature (0-100)")
	flag.DurationVar(&opts.timeout, "timeout", 30*time.Second, "Discovery timeout")
	flag.Parse()
	return opts
}

func validateOptions(opts cliOptions) error {
	if env("ZENGGE_MESH_NAME") == "" || env("ZENGGE_MESH_PASS") == "" || env("ZENGGE_DEVICE_MAC") == "" {
		return errors.New("ZENGGE_MESH_NAME, ZENGGE_MESH_PASS and ZENGGE_DEVICE_MAC are required")
	}
	ltk := env("ZENGGE_MESH_LTK")
	if ltk != "" && len([]byte(ltk)) != 16 {
		return errors.New("ZENGGE_MESH_LTK must be exactly 16 UTF-8 bytes when set")
	}
	if opts.meshID > 0xffff || opts.deviceAddr == 0 || opts.deviceAddr > 0xffff || opts.deviceType > 0xffff || opts.controlType > 0xff {
		return errors.New("mesh-id, addr, type or control-type is out of range")
	}
	if opts.timeout <= 0 {
		return errors.New("timeout must be positive")
	}
	switch opts.command {
	case "on", "off", "status":
	case "bright":
		if opts.brightness > 100 {
			return errors.New("brightness must be in 0..100")
		}
	case "rgb":
		if opts.red > 255 || opts.green > 255 || opts.blue > 255 {
			return errors.New("RGB values must be in 0..255")
		}
	case "white":
		if opts.white > 255 {
			return errors.New("white must be in 0..255")
		}
	case "ct":
		if opts.ct > 100 {
			return errors.New("color temperature must be in 0..100")
		}
	default:
		return fmt.Errorf("unsupported command %q", opts.command)
	}
	return nil
}

func run(opts cliOptions) error {
	if err := validateOptions(opts); err != nil {
		return err
	}
	meshConfig := &zengge.MeshConfig{
		MeshID:   uint16(opts.meshID),
		Name:     env("ZENGGE_MESH_NAME"),
		Password: env("ZENGGE_MESH_PASS"),
		LTK:      []byte(env("ZENGGE_MESH_LTK")),
	}
	deviceInfo := &zengge.DeviceInfo{
		Name:        "Zengge light",
		MAC:         env("ZENGGE_DEVICE_MAC"),
		MeshAddress: uint16(opts.deviceAddr),
		DeviceType:  uint16(opts.deviceType),
		ControlType: uint8(opts.controlType),
	}
	controller, err := zengge.NewBLEController(meshConfig, deviceInfo)
	if err != nil {
		return fmt.Errorf("create controller: %w", err)
	}
	defer controller.Close()

	if err := controller.Scan(opts.timeout); err != nil {
		return fmt.Errorf("scan: %w", err)
	}
	if err := controller.Connect(); err != nil {
		return fmt.Errorf("connect: %w", err)
	}

	switch opts.command {
	case "on":
		err = controller.TurnOn()
	case "off":
		err = controller.TurnOff()
	case "bright":
		err = controller.SetBrightness(uint8(opts.brightness))
	case "rgb":
		err = controller.SetRGB(uint8(opts.red), uint8(opts.green), uint8(opts.blue))
	case "white":
		err = controller.SetWhite(uint8(opts.white))
	case "ct":
		err = controller.SetColorTemperature(uint8(opts.ct))
	case "status":
		var status *zengge.LightStatus
		status, err = controller.QueryStatus()
		if err == nil {
			fmt.Println(status)
		}
	}
	if err != nil {
		return fmt.Errorf("execute %s: %w", opts.command, err)
	}
	time.Sleep(500 * time.Millisecond)
	return nil
}

func main() {
	opts := parseOptions()
	if err := run(opts); err != nil {
		fmt.Fprintln(os.Stderr, "zengge-cli:", err)
		os.Exit(1)
	}
}
