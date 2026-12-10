package engine

import (
	"reflect"
	"testing"

	"DubMan/internal/platform"
)

func TestChooseDevicePrefersAvailableAccelerator(t *testing.T) {
	priorities := platform.DefaultBackends()
	if len(priorities) == 0 {
		t.Fatal("no platform backend priority")
	}
	devices := []Device{
		{Backend: "cpu", Type: "cpu", Name: "CPU"},
		{Backend: priorities[0], Type: "gpu", Name: "GPU"},
	}
	if got := chooseDevice(devices); got != priorities[0] {
		t.Fatalf("selected backend = %q, want %q", got, priorities[0])
	}
	if got := chooseDevice([]Device{{Backend: "cpu", Type: "cpu"}}); got != "cpu" {
		t.Fatalf("CPU fallback = %q", got)
	}
}

func TestParseDeviceList(t *testing.T) {
	data := []byte(`{"schema_version":1,"devices":[{"backend":"metal","registry":"MTL","index":0,"name":"MTL0","description":"Apple GPU","type":"gpu","memory":{"free_bytes":100,"total_bytes":200}},{"backend":null,"registry":"BLAS","name":"BLAS","description":"Accelerate","type":"accel"}]}`)
	got, err := parseDevices(data)
	if err != nil {
		t.Fatal(err)
	}
	want := []Device{
		{Backend: "metal", Registry: "MTL", Index: 0, Name: "MTL0", Description: "Apple GPU", Type: "gpu"},
		{Registry: "BLAS", Name: "BLAS", Description: "Accelerate", Type: "accel"},
	}
	want[0].Memory.FreeBytes, want[0].Memory.TotalBytes = 100, 200
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("devices = %#v, want %#v", got, want)
	}
	if _, err := parseDevices([]byte(`{"devices":`)); err == nil {
		t.Fatal("malformed device json accepted")
	}
}
