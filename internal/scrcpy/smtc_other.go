//go:build !windows

package scrcpy

import "errors"

// SMTCController is a no-op stub on non-Windows platforms.
type SMTCController struct{}

// NewSMTCController returns an unsupported error on non-Windows platforms.
func NewSMTCController(hwnd uintptr, onCommand func(cmd MediaCommand, seekPosMs int64)) (*SMTCController, error) {
	return nil, errors.New("windows SMTC unsupported on this platform")
}

// Update is a no-op on non-Windows platforms.
func (c *SMTCController) Update(st DeviceMediaState, artKey string, artBytes []byte) {}

// Clear is a no-op on non-Windows platforms.
func (c *SMTCController) Clear() {}

// Close is a no-op on non-Windows platforms.
func (c *SMTCController) Close() {}
