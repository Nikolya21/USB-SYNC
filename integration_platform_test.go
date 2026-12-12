//go:build !windows && integration

package main

import pcModel "usb-sync/pcStorage"

// Tests install a temporary media probe and a PC fixture explicitly.
// Any unplanned platform access fails the test.
func collectPCInfo() (*pcModel.PCInfo, error) { panic("unexpected WMI call") }
func detectMedia() medium                     { panic("unexpected drive scan") }
