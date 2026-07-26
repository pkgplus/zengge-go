package main

import "testing"

func validOptions() cliOptions {
	return cliOptions{
		meshID: 0x1102, deviceAddr: 1, deviceType: 0x80d1, controlType: 0x0f,
		command: "on", brightness: 50, red: 255, green: 255, blue: 255, white: 255, ct: 50,
		timeout: 1,
	}
}

func setTestEnvironment(t *testing.T) {
	t.Helper()
	t.Setenv("ZENGGE_MESH_NAME", "mesh-name-000001")
	t.Setenv("ZENGGE_MESH_PASS", "mesh-pass-000001")
	t.Setenv("ZENGGE_MESH_LTK", "")
	t.Setenv("ZENGGE_DEVICE_MAC", "AA:BB:CC:DD:EE:FF")
}

func TestValidateOptions(t *testing.T) {
	setTestEnvironment(t)
	if err := validateOptions(validOptions()); err != nil {
		t.Fatalf("valid options rejected: %v", err)
	}
}

func TestValidateOptionsRejectsOverflowAndUnknownCommand(t *testing.T) {
	setTestEnvironment(t)
	cases := []cliOptions{
		func() cliOptions { o := validOptions(); o.command = "bright"; o.brightness = 300; return o }(),
		func() cliOptions { o := validOptions(); o.command = "rgb"; o.red = 256; return o }(),
		func() cliOptions { o := validOptions(); o.controlType = 256; return o }(),
		func() cliOptions { o := validOptions(); o.command = "bogus"; return o }(),
	}
	for _, opts := range cases {
		if err := validateOptions(opts); err == nil {
			t.Fatalf("invalid options accepted: %+v", opts)
		}
	}
}

func TestValidateOptionsDoesNotRequireLTKForNormalControl(t *testing.T) {
	setTestEnvironment(t)
	if err := validateOptions(validOptions()); err != nil {
		t.Fatal(err)
	}
}
