package pcStorage

import "testing"

func TestComputeHardwareFingerprintNormalization(t *testing.T) {
	fp1, raw1 := ComputeHardwareFingerprint(
		"  4c4c4544-0044-3410-8052-b5c04f383333 ",
		"abcd-1234",
		"bfebfbff000906ea",
	)
	fp2, raw2 := ComputeHardwareFingerprint(
		"4C4C4544-0044-3410-8052-B5C04F383333",
		"  ABCD-1234  ",
		"BFEBFBFF000906EA",
	)

	if fp1 != fp2 || raw1 != raw2 {
		t.Fatalf("отпечатки должны совпадать после нормализации: %s != %s", fp1, fp2)
	}
	if len(fp1) != 32 {
		t.Fatalf("ожидалась hex-строка длиной 32 символа, получено %d", len(fp1))
	}

	info := NewPCInfo(" ASUS ", " ROG ", " SKU1 ", " Gaming ", "uuid-1", "board-1", "cpu-1")
	if info.Manufacturer != "ASUS" || info.ProductName != "ROG" {
		t.Fatalf("поля не очищены от пробелов: %+v", info)
	}
}

func BenchmarkComputeHardwareFingerprint(b *testing.B) {
	for i := 0; i < b.N; i++ {
		_, _ = ComputeHardwareFingerprint(
			"4C4C4544-0044-3410-8052-B5C04F383333",
			"CN-0X1234-70163",
			"BFEBFBFF000906EA",
		)
	}
}
