//go:build ignore

// gen_winres.go generates Windows application resources:
//   - scripts/app.ico (multi-size PNG-compressed ICO matching scripts/make_icon.swift)
//   - rsrc_windows_amd64.syso (COFF .rsrc embedding RT_ICON, RT_GROUP_ICON ID 2, and PerMonitorV2 RT_MANIFEST ID 1)
//
// Usage:
//   go run scripts/gen_winres.go
package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"sort"
)

const appManifestXML = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<assembly xmlns="urn:schemas-microsoft-com:asm.v1" manifestVersion="1.0" xmlns:asmv3="urn:schemas-microsoft-com:asm.v3">
  <assemblyIdentity
    version="1.0.0.0"
    processorArchitecture="amd64"
    name="com.local.gfn-auto-vpn"
    type="win32"
  />
  <description>GFN Auto VPN</description>
  <trustInfo xmlns="urn:schemas-microsoft-com:asm.v3">
    <security>
      <requestedPrivileges>
        <requestedExecutionLevel level="asInvoker" uiAccess="false"/>
      </requestedPrivileges>
    </security>
  </trustInfo>
  <compatibility xmlns="urn:schemas-microsoft-com:compatibility.v1">
    <application>
      <supportedOS Id="{8e0f7a12-bfb3-4fe8-b9a5-48fd50a15a9a}"/>
    </application>
  </compatibility>
  <asmv3:application>
    <asmv3:windowsSettings>
      <dpiAware xmlns="http://schemas.microsoft.com/SMI/2005/WindowsSettings">true/pm</dpiAware>
      <dpiAwareness xmlns="http://schemas.microsoft.com/SMI/2016/WindowsSettings">PerMonitorV2, PerMonitor</dpiAwareness>
    </asmv3:windowsSettings>
  </asmv3:application>
  <dependency>
    <dependentAssembly>
      <assemblyIdentity
        type="win32"
        name="Microsoft.Windows.Common-Controls"
        version="6.0.0.0"
        processorArchitecture="*"
        publicKeyToken="6595b64144ccf1df"
        language="*"
      />
    </dependentAssembly>
  </dependency>
</assembly>
`

type pt struct{ x, y float64 }

// Matches scripts/make_icon.swift coordinates (converted from CoreGraphics Y-up to Y-down in 1024x1024 space).
var boltPoly = []pt{
	{560, 1024 - 785},
	{310, 1024 - 495},
	{490, 1024 - 495},
	{455, 1024 - 240},
	{715, 1024 - 530},
	{530, 1024 - 530},
}

func pointInPoly(px, py float64, poly []pt) bool {
	inside := false
	j := len(poly) - 1
	for i := 0; i < len(poly); i++ {
		xi, yi := poly[i].x, poly[i].y
		xj, yj := poly[j].x, poly[j].y
		if ((yi > py) != (yj > py)) && (px < (xj-xi)*(py-yi)/(yj-yi)+xi) {
			inside = !inside
		}
		j = i
	}
	return inside
}

// Signed distance to rounded rectangle centered at (512,512) with half-size hs and corner radius r.
func sdRoundedBox(px, py, hs, r float64) float64 {
	qx := math.Abs(px-512.0) - (hs - r)
	qy := math.Abs(py-512.0) - (hs - r)
	outside := math.Hypot(math.Max(qx, 0), math.Max(qy, 0))
	inside := math.Min(math.Max(qx, qy), 0)
	return outside + inside - r
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func blendOver(dstR, dstG, dstB, dstA, srcR, srcG, srcB, srcA float64) (float64, float64, float64, float64) {
	outA := srcA + dstA*(1-srcA)
	if outA <= 1e-9 {
		return 0, 0, 0, 0
	}
	outR := (srcR*srcA + dstR*dstA*(1-srcA)) / outA
	outG := (srcG*srcA + dstG*dstA*(1-srcA)) / outA
	outB := (srcB*srcA + dstB*dstA*(1-srcA)) / outA
	return outR, outG, outB, outA
}

func sampleIcon(x, y float64) (float64, float64, float64, float64) {
	// Outer squircle: inset 64 => half-size 448, corner radius 200.
	sd := sdRoundedBox(x, y, 448.0, 200.0)
	borderHalf := 9.0

	var r, g, b, a float64

	// Fill inside rounded rect
	if sd <= 0 {
		// Linear gradient top-left (0,0) -> bottom-right (1024,1024)
		t := clamp01((x + y) / 2048.0)
		r = 0.08*(1-t) + 0.04*t
		g = 0.11*(1-t) + 0.05*t
		b = 0.15*(1-t) + 0.07*t
		a = 1.0

		// Subtle green ambient radial glow in center
		dist := math.Hypot(x-512.0, y-512.0)
		if dist < 390.0 {
			gt := clamp01((dist - 20.0) / (390.0 - 20.0))
			glowA := 0.28 * (1.0 - gt)
			r, g, b, a = blendOver(r, g, b, a, 0.46, 0.73, 0.0, glowA)
		}
	}

	// Crisp subtle green border along sd == 0
	if math.Abs(sd) <= borderHalf {
		r, g, b, a = blendOver(r, g, b, a, 0.46, 0.73, 0.0, 0.62)
	}

	// Lightning bolt fill
	if pointInPoly(x, y, boltPoly) {
		r, g, b, a = blendOver(r, g, b, a, 0.50, 0.78, 0.04, 1.0)
	}

	return r, g, b, a
}

func renderIconPNG(size int) ([]byte, error) {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	const ss = 4 // 4x4 supersampling for crisp anti-aliasing at all sizes
	scale := 1024.0 / float64(size)

	for py := 0; py < size; py++ {
		for px := 0; px < size; px++ {
			var sumR, sumG, sumB, sumA float64
			for sy := 0; sy < ss; sy++ {
				for sx := 0; sx < ss; sx++ {
					cx := (float64(px) + (float64(sx)+0.5)/float64(ss)) * scale
					cy := (float64(py) + (float64(sy)+0.5)/float64(ss)) * scale
					sr, sg, sb, sa := sampleIcon(cx, cy)
					sumR += sr * sa
					sumG += sg * sa
					sumB += sb * sa
					sumA += sa
				}
			}
			inv := 1.0 / float64(ss*ss)
			a := sumA * inv
			var r, g, b float64
			if a > 1e-6 {
				r = (sumR * inv) / a
				g = (sumG * inv) / a
				b = (sumB * inv) / a
			}
			img.SetNRGBA(px, py, color.NRGBA{
				R: uint8(math.Round(clamp01(r) * 255)),
				G: uint8(math.Round(clamp01(g) * 255)),
				B: uint8(math.Round(clamp01(b) * 255)),
				A: uint8(math.Round(clamp01(a) * 255)),
			})
		}
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

type iconEntry struct {
	size int
	data []byte
}

func buildICO(icons []iconEntry) []byte {
	var buf bytes.Buffer
	// ICONDIR header (6 bytes)
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0)) // reserved
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1)) // type = ICO
	_ = binary.Write(&buf, binary.LittleEndian, uint16(len(icons)))

	offset := uint32(6 + 16*len(icons))
	for _, ic := range icons {
		dim := byte(ic.size)
		if ic.size >= 256 {
			dim = 0
		}
		buf.WriteByte(dim) // width
		buf.WriteByte(dim) // height
		buf.WriteByte(0)   // color count
		buf.WriteByte(0)   // reserved
		_ = binary.Write(&buf, binary.LittleEndian, uint16(1))            // planes
		_ = binary.Write(&buf, binary.LittleEndian, uint16(32))           // bit count
		_ = binary.Write(&buf, binary.LittleEndian, uint32(len(ic.data))) // bytes in res
		_ = binary.Write(&buf, binary.LittleEndian, offset)               // image offset
		offset += uint32(len(ic.data))
	}
	for _, ic := range icons {
		buf.Write(ic.data)
	}
	return buf.Bytes()
}

func buildGroupIconResource(icons []iconEntry) []byte {
	var buf bytes.Buffer
	// GRPICONDIR (6 bytes)
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0)) // reserved
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1)) // type = ICO
	_ = binary.Write(&buf, binary.LittleEndian, uint16(len(icons)))

	for idx, ic := range icons {
		dim := byte(ic.size)
		if ic.size >= 256 {
			dim = 0
		}
		buf.WriteByte(dim)
		buf.WriteByte(dim)
		buf.WriteByte(0)
		buf.WriteByte(0)
		_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
		_ = binary.Write(&buf, binary.LittleEndian, uint16(32))
		_ = binary.Write(&buf, binary.LittleEndian, uint32(len(ic.data)))
		_ = binary.Write(&buf, binary.LittleEndian, uint16(idx+1)) // RT_ICON ID (1..N)
	}
	return buf.Bytes()
}

type resItem struct {
	resType uint32
	resID   uint32
	langID  uint32
	data    []byte
}

// buildCOFFRsrc creates a minimal valid AMD64 COFF object file (.syso) containing a .rsrc section.
func buildCOFFRsrc(items []resItem) []byte {
	// Group items: type -> id -> lang
	typeMap := map[uint32]map[uint32][]resItem{}
	for _, it := range items {
		if typeMap[it.resType] == nil {
			typeMap[it.resType] = map[uint32][]resItem{}
		}
		typeMap[it.resType][it.resID] = append(typeMap[it.resType][it.resID], it)
	}

	types := make([]uint32, 0, len(typeMap))
	for t := range typeMap {
		types = append(types, t)
	}
	sort.Slice(types, func(i, j int) bool { return types[i] < types[j] })

	var rsrc bytes.Buffer
	const dirFlag = uint32(0x80000000)

	writeDirHeader := func(numIDEntries uint16) {
		_ = binary.Write(&rsrc, binary.LittleEndian, uint32(0)) // Characteristics
		_ = binary.Write(&rsrc, binary.LittleEndian, uint32(0)) // TimeDateStamp
		_ = binary.Write(&rsrc, binary.LittleEndian, uint16(0)) // MajorVersion
		_ = binary.Write(&rsrc, binary.LittleEndian, uint16(0)) // MinorVersion
		_ = binary.Write(&rsrc, binary.LittleEndian, uint16(0)) // NumberOfNamedEntries
		_ = binary.Write(&rsrc, binary.LittleEndian, numIDEntries)
	}

	// Pre-allocate root directory (Level 1)
	writeDirHeader(uint16(len(types)))
	typeOffsetPos := make([]int, len(types))
	for i, t := range types {
		_ = binary.Write(&rsrc, binary.LittleEndian, t)
		typeOffsetPos[i] = rsrc.Len()
		_ = binary.Write(&rsrc, binary.LittleEndian, uint32(0)) // patched later
	}

	type dataPatch struct {
		entryOffsetPos int
		dataOffsetPos  int
		data           []byte
	}
	var patches []dataPatch

	// Level 2 (Name/ID) and Level 3 (Lang)
	for ti, t := range types {
		lvl2Start := uint32(rsrc.Len())
		binary.LittleEndian.PutUint32(rsrc.Bytes()[typeOffsetPos[ti]:], lvl2Start|dirFlag)

		ids := make([]uint32, 0, len(typeMap[t]))
		for id := range typeMap[t] {
			ids = append(ids, id)
		}
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })

		writeDirHeader(uint16(len(ids)))
		idOffsetPos := make([]int, len(ids))
		for ii, id := range ids {
			_ = binary.Write(&rsrc, binary.LittleEndian, id)
			idOffsetPos[ii] = rsrc.Len()
			_ = binary.Write(&rsrc, binary.LittleEndian, uint32(0))
		}

		for ii, id := range ids {
			lvl3Start := uint32(rsrc.Len())
			binary.LittleEndian.PutUint32(rsrc.Bytes()[idOffsetPos[ii]:], lvl3Start|dirFlag)

			langs := typeMap[t][id]
			sort.Slice(langs, func(i, j int) bool { return langs[i].langID < langs[j].langID })

			writeDirHeader(uint16(len(langs)))
			for _, item := range langs {
				_ = binary.Write(&rsrc, binary.LittleEndian, item.langID)
				pos := rsrc.Len()
				_ = binary.Write(&rsrc, binary.LittleEndian, uint32(0))
				patches = append(patches, dataPatch{entryOffsetPos: pos, data: item.data})
			}
		}
	}

	// IMAGE_RESOURCE_DATA_ENTRY records (16 bytes each)
	var relocOffsets []uint32
	for i := range patches {
		dataEntryOff := uint32(rsrc.Len())
		binary.LittleEndian.PutUint32(rsrc.Bytes()[patches[i].entryOffsetPos:], dataEntryOff)

		patches[i].dataOffsetPos = rsrc.Len()
		relocOffsets = append(relocOffsets, uint32(patches[i].dataOffsetPos))
		_ = binary.Write(&rsrc, binary.LittleEndian, uint32(0))                      // OffsetToData (patched + relocated)
		_ = binary.Write(&rsrc, binary.LittleEndian, uint32(len(patches[i].data)))   // Size
		_ = binary.Write(&rsrc, binary.LittleEndian, uint32(0))                      // CodePage
		_ = binary.Write(&rsrc, binary.LittleEndian, uint32(0))                      // Reserved
	}

	// Raw resource payloads (4-byte aligned)
	for i := range patches {
		for rsrc.Len()%4 != 0 {
			rsrc.WriteByte(0)
		}
		payloadOff := uint32(rsrc.Len())
		binary.LittleEndian.PutUint32(rsrc.Bytes()[patches[i].dataOffsetPos:], payloadOff)
		rsrc.Write(patches[i].data)
	}
	for rsrc.Len()%4 != 0 {
		rsrc.WriteByte(0)
	}

	rsrcBytes := rsrc.Bytes()

	// Assemble full COFF file
	const (
		coffHeaderSize    = 20
		sectionHeaderSize = 40
		relocSize         = 10
		machineAMD64      = 0x8664
		relAMD64Addr32NB  = 0x0003
	)
	rawDataPtr := uint32(coffHeaderSize + sectionHeaderSize)
	relocsPtr := rawDataPtr + uint32(len(rsrcBytes))
	symTabPtr := relocsPtr + uint32(len(relocOffsets)*relocSize)

	var out bytes.Buffer
	// COFF File Header (20 bytes)
	_ = binary.Write(&out, binary.LittleEndian, uint16(machineAMD64)) // Machine
	_ = binary.Write(&out, binary.LittleEndian, uint16(1))            // NumberOfSections
	_ = binary.Write(&out, binary.LittleEndian, uint32(0))            // TimeDateStamp
	_ = binary.Write(&out, binary.LittleEndian, symTabPtr)            // PointerToSymbolTable
	_ = binary.Write(&out, binary.LittleEndian, uint32(1))            // NumberOfSymbols
	_ = binary.Write(&out, binary.LittleEndian, uint16(0))            // SizeOfOptionalHeader
	_ = binary.Write(&out, binary.LittleEndian, uint16(0x0104))       // Characteristics (32/line-nums stripped safe default)

	// Section Header ".rsrc" (40 bytes)
	var secName [8]byte
	copy(secName[:], ".rsrc")
	out.Write(secName[:])
	_ = binary.Write(&out, binary.LittleEndian, uint32(0))                  // VirtualSize
	_ = binary.Write(&out, binary.LittleEndian, uint32(0))                  // VirtualAddress
	_ = binary.Write(&out, binary.LittleEndian, uint32(len(rsrcBytes)))     // SizeOfRawData
	_ = binary.Write(&out, binary.LittleEndian, rawDataPtr)                 // PointerToRawData
	_ = binary.Write(&out, binary.LittleEndian, relocsPtr)                  // PointerToRelocations
	_ = binary.Write(&out, binary.LittleEndian, uint32(0))                  // PointerToLinenumbers
	_ = binary.Write(&out, binary.LittleEndian, uint16(len(relocOffsets)))  // NumberOfRelocations
	_ = binary.Write(&out, binary.LittleEndian, uint16(0))                  // NumberOfLinenumbers
	_ = binary.Write(&out, binary.LittleEndian, uint32(0x40000040))         // Characteristics: INITIALIZED_DATA | MEM_READ

	// Section Data
	out.Write(rsrcBytes)

	// Relocation Table (10 bytes per entry)
	for _, va := range relocOffsets {
		_ = binary.Write(&out, binary.LittleEndian, va)                      // VirtualAddress
		_ = binary.Write(&out, binary.LittleEndian, uint32(0))               // SymbolTableIndex (.rsrc)
		_ = binary.Write(&out, binary.LittleEndian, uint16(relAMD64Addr32NB))
	}

	// Symbol Table (1 symbol = 18 bytes)
	out.Write(secName[:])                                        // Name ".rsrc"
	_ = binary.Write(&out, binary.LittleEndian, uint32(0))       // Value
	_ = binary.Write(&out, binary.LittleEndian, int16(1))        // SectionNumber (1-based)
	_ = binary.Write(&out, binary.LittleEndian, uint16(0))       // Type
	out.WriteByte(3)                                             // StorageClass = IMAGE_SYM_CLASS_STATIC
	out.WriteByte(0)                                             // NumberOfAuxSymbols

	// String Table (4 bytes length = empty)
	_ = binary.Write(&out, binary.LittleEndian, uint32(4))

	return out.Bytes()
}

func main() {
	sizes := []int{16, 32, 48, 256}
	icons := make([]iconEntry, 0, len(sizes))
	for _, sz := range sizes {
		pngBytes, err := renderIconPNG(sz)
		if err != nil {
			panic(err)
		}
		icons = append(icons, iconEntry{size: sz, data: pngBytes})
	}

	icoBytes := buildICO(icons)
	icoPath := filepath.Join("scripts", "app.ico")
	if err := os.WriteFile(icoPath, icoBytes, 0o644); err != nil {
		panic(err)
	}
	fmt.Printf("Generated %s (%d bytes)\n", icoPath, len(icoBytes))

	var items []resItem
	const (
		rtIcon      = 3
		rtGroupIcon = 14
		rtManifest  = 24
		langENUS    = 0x0409
	)
	for i, ic := range icons {
		items = append(items, resItem{
			resType: rtIcon,
			resID:   uint32(i + 1),
			langID:  langENUS,
			data:    ic.data,
		})
	}
	items = append(items, resItem{
		resType: rtGroupIcon,
		resID:   2, // matches webview2.WindowOptions{IconId: 2}
		langID:  langENUS,
		data:    buildGroupIconResource(icons),
	})
	items = append(items, resItem{
		resType: rtManifest,
		resID:   1, // CREATEPROCESS_MANIFEST_RESOURCE_ID
		langID:  langENUS,
		data:    []byte(appManifestXML),
	})

	sysoBytes := buildCOFFRsrc(items)
	sysoPath := "rsrc_windows_amd64.syso"
	if err := os.WriteFile(sysoPath, sysoBytes, 0o644); err != nil {
		panic(err)
	}
	fmt.Printf("Generated %s (%d bytes)\n", sysoPath, len(sysoBytes))
}
