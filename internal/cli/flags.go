package cli

// Flags holds all command-line flags
type Flags struct {
	Model    string
	Setup    bool
	Copy     bool
	Question bool
	Exec     bool
	Verbose  bool
	Mode     string // harness (default) | command | question
}

var flags Flags
