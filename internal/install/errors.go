package install

import "fmt"

const (
	CodeNoNetwork       = "no-network"
	CodeHashMismatch    = "hash-mismatch"
	CodeFileLocked      = "file-locked"
	CodeNoMinecraft     = "no-minecraft"
	CodeManifestInvalid = "manifest-invalid"
	CodeDiskFull        = "disk-full"
	CodeLauncherRunning = "launcher-running"
)

type UserError struct {
	Code string
	Err  error
}

func (e *UserError) Error() string {
	if e.Err == nil {
		return e.Code
	}
	return fmt.Sprintf("%s: %v", e.Code, e.Err)
}

func (e *UserError) Unwrap() error {
	return e.Err
}
