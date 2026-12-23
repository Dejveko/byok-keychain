package main

import (
	"image/png"
	"log"
	"os"

	"github.com/tc-hib/winres"
)

// genwinres generates rsrc_windows_amd64.syso prior to `go build` on Windows,
// embedding multi-size app icons and a Per-Monitor V2 HiDPI manifest.
func main() {
	f, err := os.Open("assets/icon.png")
	if err != nil {
		log.Fatalf("open assets/icon.png: %v", err)
	}
	defer f.Close()

	img, err := png.Decode(f)
	if err != nil {
		log.Fatalf("decode icon.png: %v", err)
	}

	icon, err := winres.NewIconFromResizedImage(img, []int{256, 64, 48, 32, 16})
	if err != nil {
		log.Fatalf("resize icon: %v", err)
	}

	var rs winres.ResourceSet
	if err := rs.SetIcon(winres.ID(1), icon); err != nil {
		log.Fatalf("set icon: %v", err)
	}

	rs.SetManifest(winres.AppManifest{
		Description:         "BYOK Keychain Desktop Client",
		DPIAwareness:        winres.DPIPerMonitorV2,
		UseCommonControlsV6: true,
	})

	out, err := os.Create("rsrc_windows_amd64.syso")
	if err != nil {
		log.Fatalf("create syso: %v", err)
	}
	defer out.Close()

	if err := rs.WriteObject(out, winres.ArchAMD64); err != nil {
		log.Fatalf("write syso: %v", err)
	}
}
