//go:build windows

package pcStorage

import (
	"fmt"

	"github.com/yusufpapurcu/wmi"
)

type win32ComputerSystemProduct struct {
	Vendor    string
	Name      string
	SKUNumber string
	UUID      string
}

type win32ComputerSystem struct {
	SystemFamily string
}

type win32BaseBoard struct {
	Product      string
	SerialNumber string
}

type win32Processor struct {
	ProcessorId  string
	SerialNumber string
}

func CollectPCInfo() (*PCInfo, error) {
	var sysProd []win32ComputerSystemProduct
	if err := wmi.Query("SELECT Vendor, Name, SKUNumber, UUID FROM Win32_ComputerSystemProduct", &sysProd); err != nil {
		return nil, fmt.Errorf("failed to query Win32_ComputerSystemProduct: %w", err)
	}

	var compSys []win32ComputerSystem
	if err := wmi.Query("SELECT SystemFamily FROM Win32_ComputerSystem", &compSys); err != nil {
		return nil, fmt.Errorf("failed to query Win32_ComputerSystem: %w", err)
	}

	var boards []win32BaseBoard
	if err := wmi.Query("SELECT Product, SerialNumber FROM Win32_BaseBoard", &boards); err != nil {
		return nil, fmt.Errorf("failed to query Win32_BaseBoard: %w", err)
	}

	var cpus []win32Processor
	if err := wmi.Query("SELECT ProcessorId, SerialNumber FROM Win32_Processor", &cpus); err != nil {
		return nil, fmt.Errorf("failed to query Win32_Processor: %w", err)
	}

	var vendor, name, sku, uuid string
	if len(sysProd) > 0 {
		vendor = sysProd[0].Vendor
		name = sysProd[0].Name
		sku = sysProd[0].SKUNumber
		uuid = sysProd[0].UUID
	}

	var family string
	if len(compSys) > 0 {
		family = compSys[0].SystemFamily
	}

	var boardProduct, boardSerial string
	if len(boards) > 0 {
		boardProduct = boards[0].Product
		boardSerial = boards[0].SerialNumber
	}

	// В Win32_Processor SerialNumber часто пустой, а ProcessorId заполнен — берём то, что есть
	var cpuSerial string
	if len(cpus) > 0 {
		if cpus[0].SerialNumber != "" {
			cpuSerial = cpus[0].SerialNumber
		} else {
			cpuSerial = cpus[0].ProcessorId
		}
	}

	productName := name
	if productName == "" {
		productName = boardProduct
	}

	return NewPCInfo(
		vendor,
		productName,
		sku,
		family,
		uuid,
		boardSerial,
		cpuSerial,
	), nil
}
