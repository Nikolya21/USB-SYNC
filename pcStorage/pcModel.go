package pcStorage

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

type PCInfo struct {
	Manufacturer string `json:"manufacturer"`
	ProductName  string `json:"product_name"`
	SKU          string `json:"sku,omitempty"`
	Family       string `json:"family,omitempty"`

	Fingerprint     string   `json:"fingerprint"`
	RawFingerprint  [16]byte `json:"-"`
	systemUUID      string
	baseboardSerial string
	processorSerial string
}

func ComputeHardwareFingerprint(systemUUID, baseboardSerial, processorSerial string) (string, [16]byte) {
	normalize := func(s string) string {
		return strings.ToUpper(strings.TrimSpace(s))
	}
	canonical := strings.Join([]string{
		"uuid=" + normalize(systemUUID),
		"board=" + normalize(baseboardSerial),
		"cpu=" + normalize(processorSerial),
	}, "\n")

	sum := sha256.Sum256([]byte(canonical))
	var shortSHA256 [16]byte
	copy(shortSHA256[:], sum[:16])
	return hex.EncodeToString(shortSHA256[:]), shortSHA256
}

func NewPCInfo(
	manufacturer string,
	productName string,
	sku string,
	family string,
	systemUUID string,
	baseboardSerial string,
	processorSerial string,
) *PCInfo {
	fp, rawFP := ComputeHardwareFingerprint(systemUUID, baseboardSerial, processorSerial)
	return &PCInfo{
		Manufacturer:    strings.TrimSpace(manufacturer),
		ProductName:     strings.TrimSpace(productName),
		SKU:             strings.TrimSpace(sku),
		Family:          strings.TrimSpace(family),
		Fingerprint:     fp,
		RawFingerprint:  rawFP,
		systemUUID:      strings.TrimSpace(systemUUID),
		baseboardSerial: strings.TrimSpace(baseboardSerial),
		processorSerial: strings.TrimSpace(processorSerial),
	}
}
