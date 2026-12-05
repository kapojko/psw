package cli

// Flags holds all command-line flags
type Flags struct {
	Model       string
	Setup       bool
	Copy        bool
	Question    bool
	Exec        bool
	Verbose     bool
	Mode        string // harness (default) | command | question
	Device      string // -d/--device: "auto" (default), "cpu", or a Vulkan device name
	ListDevices bool   // --list-devices: print engine devices and exit
}

var flags Flags
