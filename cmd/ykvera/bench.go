package main

import (
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"time"

	"lukechampine.com/adiantum"

	"ykvera/internal/ccxts"
	"ykvera/internal/vc"
)

const benchTime = time.Second

// cmdBench compares sector-encryption speed on this machine. It measures the
// cipher alone, on one core; the FUSE + hdiutil path adds its own overhead.
func cmdBench() error {
	fmt.Println("Sector encryption, one core, cipher only (FUSE + hdiutil add overhead on top).")
	fmt.Println()
	fmt.Printf("  %-34s %7s %10s  %s\n", "implementation", "sector", "speed", "VeraCrypt-compatible")

	for _, c := range vc.Ciphers {
		bps, err := vc.Throughput(c, benchTime)
		if err != nil {
			return err
		}
		row(c.String()+"-XTS (go-encryptions/xts)", 512, bps, "yes (in use)")
	}

	if err := ccxts.SelfTest(); err != nil {
		fmt.Printf("  %-34s %7s %10s  %v\n", "AES-XTS (Apple CommonCrypto)", "-", "-", err)
	} else {
		bps, err := benchCommonCrypto()
		if err != nil {
			return err
		}
		row("AES-XTS (Apple CommonCrypto)", 512, bps, "yes (self-test passed; Go is faster)")
	}

	for _, sector := range []int{512, 4096} {
		row("Adiantum XChaCha12 (lukechampine)", sector, benchAdiantum(sector), "no (own format needed)")
	}
	return nil
}

func row(name string, sector int, bps float64, note string) {
	fmt.Printf("  %-34s %6dB %7.0f MB/s  %s\n", name, sector, bps/1e6, note)
}

// measure runs fn on a 1 MiB buffer until benchTime has passed.
func measure(fn func(buf []byte, iter uint64) error) (float64, error) {
	buf := make([]byte, 1<<20)
	rand.Read(buf)
	var n int64
	start := time.Now()
	for i := uint64(0); time.Since(start) < benchTime; i++ {
		if err := fn(buf, i); err != nil {
			return 0, err
		}
		n += int64(len(buf))
	}
	return float64(n) / time.Since(start).Seconds(), nil
}

func benchCommonCrypto() (float64, error) {
	key := make([]byte, 64)
	rand.Read(key)
	c, err := ccxts.New(key)
	if err != nil {
		return 0, err
	}
	defer c.Close()
	const perBuf = (1 << 20) / ccxts.SectorSize
	return measure(func(buf []byte, i uint64) error {
		return c.EncryptSectors(buf, i*perBuf) // one cgo call per 2048 sectors
	})
}

func benchAdiantum(sector int) float64 {
	key := make([]byte, 32)
	rand.Read(key)
	a := adiantum.New(key)
	tweak := make([]byte, 32)
	bps, _ := measure(func(buf []byte, i uint64) error {
		for off := 0; off < len(buf); off += sector {
			binary.LittleEndian.PutUint64(tweak, i<<32|uint64(off/sector))
			a.Encrypt(buf[off:off+sector], tweak)
		}
		return nil
	})
	return bps
}
