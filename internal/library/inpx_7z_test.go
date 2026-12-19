package library

import (
	"archive/zip"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf16"

	"ader/internal/book"
	"ader/internal/bookfile"

	"github.com/bodgit/sevenzip"
)

// Real 7z fixture bytes. They contain synthetic FB2/EPUB content only.
const (
	fixture7zFlibusta   = "N3q8ryccAASjclhJEAEAAAAAAAAiAAAAAAAAAOduTsngAXwAil0AHhGJJjPZvDvmec9to3EqFkDfLoTPW156hzN+Db6/Lm5zhyfweQR15tzbZjXHO3Grvy/o6VExyO9LU3akSv0raCtyZ+Wcf7j5w9D7CSFaAe9rDN/GUq7leQhw1ch4bND8pC4iEOlak7A6Dtz9XzHJ3CYKaSrWfb1ZW2IYoZZ4P02Yw0CfFF8g0bQAAAAAgTMHrg/VMA2NlmwpH0gdmrW3Yqr7aFPLSYwjGZLyRQo2gBJQ+e07Z0Rypt7xDkAw/rtTpGtUNrGw+R76AOYv2pu+JzwgOWqhc/llwD8DOU8wzlQZzwkfol5OtO7CBPU27u/GrjorhIQZ47K8knTesQ5atO+vExqk1AAAABcGgJIBCX4ABwsBAAEjAwEBBV0AEAAADICqCgEKbbGPAAA="
	fixture7zShared     = "N3q8ryccAAQ5eAxsbwAAAAAAAABaAAAAAAAAAMdjftXgALEAZ10AHhGJJjPZvDvmec7rTBC/hUZX5HwU5d1ovSCzhtsidD5+RhO83LligZUes2LpcHsU+I0DGyNpXl/x+Z96cKxJ92jDtQuDlw14Y5apOutf80dJfflvXvABmPFU7JP0y0m0R3QZRDQAAAABBAYAAQlvAAcLAQABISEBAAyAsgAICgGLxQfkAAAFARkLAAAAAAAAAAAAAAAREwBiAG8AbwBrAC4AZgBiADIAAAAZABQKAQAQQTXlx4/dARUGAQAggKSBAAA="
	fixture7zCollection = "N3q8ryccAAQnNSNGkgIAAAAAAAAjAAAAAAAAAFc1+LXgBFQCAl0AHhGJJjPZvDvmec7rTBC/hUZX5HwU5d1ovSCzhtsidD5+RhO83LligZUes2Lhnu3Gt+8u7r1Z0Xh3ZindiGJfmeN1ai0Mmbjpvd1RBtpVgZ+96lidJDOr86Sj2dG/VVa7l0jfBoPVo+486A6oq55XZrUokVrJkMDk0s2Yyx96u2IljZmjXbCwFvLlIfCbWn3TisETp8CQlXWXEM1IQ4EtTOVsslDeNO2bwj927bqbuKjQLSQTuK/PCu9bcIDYZ64KGaAiSF6qweK1BiLBO49mEtXbV6z20FqXaHzD+b3E+2MJhOwjLFHv8VcZ6lPpdvc7cF+6Zx9zD76nyMbVdS/u+bWRb4Lle1pKA7UKjftlCa8OWNs0jsodW9p4HxYJQS04FxKCIdadobP2JrQBfILu+TPCE/LjPkA9mtHtuX+CcC4rmSbt/7GmaFudsbzM3fRrYNa85Zfn3eca/7jcABB4DokRC+pksNODF7ACCHFVvMhSaHXSy03DulmuBCLHzR0ElRNd52E/b12AhZN6eb4OASJEvvznmfe2r5lK9u3fgksBL6arnhGqZV9FebAbjK0ou27w6GCcNgfU//ztLLc2lXVC3mI4bTNAEchQky3zLsxi+6f3W+PjAbVxACWVoU7gqr4Ihzq+Rol2bpmTtyYp9ti/m0SA9J1+hbn3ZZ54MYbmAAAAAIEzB64P1UMLC7nGZtqN8/MDo9DSESCo5Pc4YzaPUoxoA565L3YmyxtBJ/bXwYxlcitYEBlpesqHCCAZEZRyV1Q1hrTNdXsB9XIqQSHB41qAkasl4VG7IHdCLvoC6CxCzx5E9tTzOo5VVaftAF4GKZP/FbhZ7XafvqthdW5HSx0l14TCAAAAFwaCCgEJgIgABwsBAAEjAwEBBV0AEAAADICyCgHFfFyOAAA="
	fixture7zDuplicate  = "N3q8ryccAAQgpkTQXgEAAAAAAAB2AAAAAAAAAFH2gNU8RmljdGlvbkJvb2s+PGRlc2NyaXB0aW9uPjx0aXRsZS1pbmZvPjxib29rLXRpdGxlPkR1cGxpY2F0ZSBPbmUgQTwvYm9vay10aXRsZT48L3RpdGxlLWluZm8+PC9kZXNjcmlwdGlvbj48Ym9keT48c2VjdGlvbj48cD5EdXBsaWNhdGUgYm9keSBBPC9wPjwvc2VjdGlvbj48L2JvZHk+PC9GaWN0aW9uQm9vaz4KPEZpY3Rpb25Cb29rPjxkZXNjcmlwdGlvbj48dGl0bGUtaW5mbz48Ym9vay10aXRsZT5EdXBsaWNhdGUgT25lIEI8L2Jvb2stdGl0bGU+PC90aXRsZS1pbmZvPjwvZGVzY3JpcHRpb24+PGJvZHk+PHNlY3Rpb24+PHA+RHVwbGljYXRlIGJvZHkgQjwvcD48L3NlY3Rpb24+PC9ib2R5PjwvRmljdGlvbkJvb2s+CgEEBgACCYCvgK8ABwsCAAEBAAEBAAyAr4CvAAgKAS+vV3v854RBAAAFAhkBABEhAG8AbgBlAC4AZgBiADIAAABvAG4AZQAuAGYAYgAyAAAAGQIAABQSAQCBMsrrx4/dAaKAyuvHj90BFQoBACCApIEggKSBAAA="
	fixture7zAlternate  = "N3q8ryccAATBX2HOuQAAAAAAAAA2AAAAAAAAAEwne4c8RmljdGlvbkJvb2s+PGRlc2NyaXB0aW9uPjx0aXRsZS1pbmZvPjxi" +
		"b29rLXRpdGxlPkFsdGVybmF0ZSBWb2x1bWUgQm9vazwvYm9vay10aXRsZT48L3RpdGxlLWluZm8+PC9kZXNjcmlwdGlvbj48" +
		"Ym9keT48c2VjdGlvbj48cD5BbHRlcm5hdGUgdm9sdW1lIGJvZHk8L3A+PC9zZWN0aW9uPjwvYm9keT48L0ZpY3Rpb25Cb29r" +
		"PgEEBgABCYC5AAcLAQABAQAMgLkACAoBVOX7kQAABQEREwBiAG8AbwBrAC4AZgBiADIAAAAAAA=="
	fixture7zDirectoryOnly = "N3q8ryccAARvQQDFAAAAAAAAAAAdAAAAAAAAALIr9C8BBQEOAYAREwBzAGEAbQBlAC4AZgBiADIAAAAAAA=="
	fixture7zDirectoryPair = "N3q8ryccAAReJuPPtQAAAAAAAABOAAAAAAAAAAiHiEQ8RmljdGlvbkJvb2s+PGRlc2NyaXB0aW9uPjx0aXRsZS1pbmZvPjxi" +
		"b29rLXRpdGxlPkRpcmVjdG9yeSBQYWlyIEJvb2s8L2Jvb2stdGl0bGU+PC90aXRsZS1pbmZvPjwvZGVzY3JpcHRpb24+PGJv" +
		"ZHk+PHNlY3Rpb24+PHA+RGlyZWN0b3J5IHBhaXIgYm9keTwvcD48L3NlY3Rpb24+PC9ib2R5PjwvRmljdGlvbkJvb2s+AQQG" +
		"AAEJgLUABwsBAAEBAAyAtQAICgHqkfMGAAAFAg4BgA8BABElAHMAYQBtAGUALgBmAGIAMgAAAHMAYQBtAGUALgBmAGIAMgAA" +
		"AAAA"
	fixture7zDamagedCopy = "N3q8ryccAARqik92tgAAAAAAAAA8AAAAAAAAAC+H24I8RmljdGlvbkJvb2s+PGRlc2NyaXB0aW9uPjx0aXRsZS1pbmZvPjxi" +
		"b29rLXRpdGxlPkNoZWNrc3VtIEFsdGVyZWQhPC9ib29rLXRpdGxlPjwvdGl0bGUtaW5mbz48L2Rlc2NyaXB0aW9uPjxib2R5" +
		"PjxzZWN0aW9uPjxwPkNoZWNrc3VtIG9yaWdpbmFsIGJvZHk8L3A+PC9zZWN0aW9uPjwvYm9keT48L0ZpY3Rpb25Cb29rPgEE" +
		"BgABCYC2AAcLAQABAQAMgLYACAoB7ytwZwAABQERGQBkAGEAbQBhAGcAZQBkAC4AZgBiADIAAAAAAA=="
	fixture7zPPMd = "N3q8ryccAARsOcz6YgAAAAAAAABiAAAAAAAAACslb0wAPAzzlY65uwwlzfCuwsAZQxzNx0tBlFm6abSQZ22LR/vfXbVnPULW" +
		"9ahwFj5eyyW84V8E5He+hQ0z0eP4Hpy+Oms3nk4ilKY1NClAWLnl4N9v/zePQbAwJR1XRQmm66gAAAEEBgABCWIABwsBAAEj" +
		"AwQBBQYAAAEADIC4AAgKAfq27GsAAAUBGQUAAAAAABEXADEAOAA2ADAANQA2AC4AZgBiADIAAAAZBAAAAAAUCgEAIa0uscuP" +
		"3QEVBgEAIICkgQAA"
	fixture7zZstdSolid = "N3q8ryccAAQrTawNuAEAAAAAAABaAAAAAAAAAKg+MdYotS/9BFgkBACSBhUYoKU6SIWumxALv4lR0h/h5yBkL9lVfwEDxDpb" +
		"BHdnVOeWNySXFVAZDzO2vLnzGf0FaccqAJKrZCrLBjig3xhPSDqcY3WN6bpKl8FOGtFfpOsaGnAQAMr+uFwQpNZsB8UM2IOD" +
		"MBwAcwDqnZtqsENLPWLyHRdf4WBd8ZYoE6Rr6gECABBBAgAQQQIAEEECABBBAgAQQQIAEEECABBBAgAQQQIAEEECABBBAgAQ" +
		"QQIAEEECABBBAgAQQQIAEEECABBBAgAQQQIAEEECABBBAgAQQQIAEEECABBBAgAQQQIAEEECABBBAgAQQQIAEEECABBBAgAQ" +
		"QQIAEEECABBBAgAQQQIAEEECABBBAgAQQQIAEEECABBBAgAQQQIAEEECABBBAgAQQQIAEEECABBBAgAQQQIAEEECABBBAgAQ" +
		"QQIAEEECABBBAgAQQQIAEEECABBBAgAQQQIAEEECABBBAgAQQQIAEEECABBBAgAQQQIAEEECABBBAgAQQQIAEEFFAQDwPC9w" +
		"Pjwvc2VjdGlvbj48L2JvZHk+PC9GaUJvb2s+AgDRFOalarEC9/doygEEBgABCYG4AAcLAQABBAT3EQEM4FUBgAAIDQIJgLIK" +
		"ASN/705KQlHjAAAFAhEpAGUAYQByAGwAeQAuAGYAYgAyAAAAbABhAHQAZQByAC4AZgBiADIAAAAAAA=="
	fixture7zBrokenEPUB = "N3q8ryccAASVvu9p+QIAAAAAAAA8AAAAAAAAAER6UoFQSwMEFAAAAAAA2ZGTXW9hqywUAAAAFAAAAAgAAABtaW1ldHlwZWFw" +
		"cGxpY2F0aW9uL2VwdWIremlwUEsDBBQAAAAIANmRk12WWHmsngAAACcBAAAWAAAATUVUQS1JTkYvY29udGFpbmVyLnhtbK2P" +
		"UQ7CMAxDrzL1F4X+V9uuABInCF3GKtqkajPYbo9AMDgA/vKHbT23XlgxMJVmSZFrZ+bCTrCG6hgTVafeSSYexM+JWN0r5raa" +
		"6dsiomOIVL+2GecYIaNOnTkcT/bwF9mM/ooXgg8M3INOgHCjskIUvkBgpcIY4Qm/lzyaJtEQEHTN1BnMOQaPGoSt0DlXeE/u" +
		"lhSN7Vv7c8ZuJ/sHUEsDBBQAAAAIANmRk11Xy+CLFQAAABMAAAB+AAAAT1BTL09PT09PT09PT09PT09PT09PT09PT09PT09P" +
		"T09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT08vcGFja2FnZS1kb2N1bWVudC13aXRoLWEtdmVy" +
		"eS1sb25nLWludGVybmFsLW5hbWUub3BmsylITM5OTE+1s8lNLUlMSSxJtAMAUEsBAhQDFAAAAAAA2ZGTXW9hqywUAAAAFAAA" +
		"AAgAAAAAAAAAAAAAAIABAAAAAG1pbWV0eXBlUEsBAhQDFAAAAAgA2ZGTXZZYeayeAAAAJwEAABYAAAAAAAAAAAAAAIABOgAA" +
		"AE1FVEEtSU5GL2NvbnRhaW5lci54bWxQSwECFAMUAAAACADZkZNdV8vgixUAAAATAAAAfgAAAAAAAAAAAAAAgAEMAQAAT1BT" +
		"L09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT08v" +
		"cGFja2FnZS1kb2N1bWVudC13aXRoLWEtdmVyeS1sb25nLWludGVybmFsLW5hbWUub3BmUEsFBgAAAAADAAMAJgEAAL0BAAAA" +
		"AAEEBgABCYL5AAcLAQABAQAMgvkACAoBFdhXqgAABQERGQBiAHIAbwBrAGUAbgAuAGUAcAB1AGIAAAAAAA=="
)

const sevenZipNoFolderSchema = "AUTHOR;GENRE;TITLE;SERIES;SERNO;FILE;SIZE;LIBID;DEL;EXT;DATE;LANG;LIBRATE;KEYWORDS"

func decodeSevenZipFixture(t *testing.T, encoded string) []byte {
	t.Helper()
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatalf("decode 7z fixture: %v", err)
	}
	if len(data) < 6 || string(data[:6]) != "7z\xbc\xaf\x27\x1c" {
		t.Fatalf("fixture is not a 7z archive: %x", data[:min(6, len(data))])
	}
	return data
}

func writeSevenZipFixture(t *testing.T, path, encoded string) {
	t.Helper()
	data := decodeSevenZipFixture(t, encoded)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
}

func writeSevenZipInferredCatalog(t *testing.T, root, title string) {
	t.Helper()
	writeZipMembers(t, filepath.Join(root, "catalog.inpx"),
		zipTestEntry{name: "structure.info", data: []byte(sevenZipNoFolderSchema)},
		zipTestEntry{name: "volume.inp", data: tableText(
			defaultSchemaRow("Catalog Author", title, "", "", "book", "1", "0", "fb2"),
		)},
	)
}

type native7zCoder struct {
	id            []byte
	props         []byte
	in            uint64
	out           uint64
	explicitSizes bool
}

func (coder native7zCoder) inOut() (uint64, uint64) {
	if coder.explicitSizes {
		return coder.in, coder.out
	}
	in, out := coder.in, coder.out
	if in == 0 {
		in = 1
	}
	if out == 0 {
		out = 1
	}
	return in, out
}

type native7zFolder struct {
	coders      []native7zCoder
	unpackSizes []uint64
	crc         *uint32
}

type native7zFile struct {
	name        string
	emptyStream bool
	emptyFile   bool
}

type native7zSpec struct {
	packData         []byte
	packPos          uint64
	packSizes        []uint64
	folders          []native7zFolder
	files            []native7zFile
	substreams       bool
	streams          []uint64
	streamSizes      [][]uint64
	streamSizesRaw   []byte
	omitStreamsTable bool
}

func append7zUint64(dst []byte, value uint64) []byte {
	if value < 0x80 {
		return append(dst, byte(value))
	}
	for bytes := 1; bytes <= 7; bytes++ {
		if value < uint64(1)<<(8+7*bytes) {
			dst = append(dst, byte(0xff<<(8-bytes))|byte(value>>(8*bytes)))
			for i := 0; i < bytes; i++ {
				dst = append(dst, byte(value>>(8*i)))
			}
			return dst
		}
	}
	dst = append(dst, 0xff)
	for i := 0; i < 8; i++ {
		dst = append(dst, byte(value>>(8*i)))
	}
	return dst
}

func append7zBoolBits(dst []byte, bits []bool) []byte {
	for i := 0; i < len(bits); i += 8 {
		var packed byte
		for j := 0; j < 8 && i+j < len(bits); j++ {
			if bits[i+j] {
				packed |= 1 << (7 - j)
			}
		}
		dst = append(dst, packed)
	}
	return dst
}

func append7zFolderHeader(dst []byte, folder native7zFolder) []byte {
	dst = append7zUint64(dst, uint64(len(folder.coders)))
	var totalIn, totalOut uint64
	for _, coder := range folder.coders {
		in, out := coder.inOut()
		totalIn += in
		totalOut += out
		flags := byte(len(coder.id) & 0x0f)
		hasSizes := coder.explicitSizes || in != 1 || out != 1
		if hasSizes {
			flags |= 0x10
		}
		if len(coder.props) > 0 {
			flags |= 0x20
		}
		dst = append(dst, flags)
		dst = append(dst, coder.id...)
		if hasSizes {
			dst = append7zUint64(dst, in)
			dst = append7zUint64(dst, out)
		}
		if len(coder.props) > 0 {
			dst = append7zUint64(dst, uint64(len(coder.props)))
			dst = append(dst, coder.props...)
		}
	}
	if totalOut == 0 {
		return dst
	}
	bindCount := totalOut - 1
	boundIn := make([]bool, totalIn)
	for i := uint64(1); i <= bindCount; i++ {
		dst = append7zUint64(dst, i)
		dst = append7zUint64(dst, i-1)
		if i < totalIn {
			boundIn[i] = true
		}
	}
	if totalIn-bindCount != 1 {
		for i := uint64(0); i < totalIn; i++ {
			if !boundIn[i] {
				dst = append7zUint64(dst, i)
			}
		}
	}
	return dst
}

func buildNative7z(spec native7zSpec) []byte {
	header := []byte{0x01}
	if !spec.omitStreamsTable {
		header = append(header, 0x04)
		if len(spec.packSizes) > 0 {
			header = append(header, 0x06)
			header = append7zUint64(header, spec.packPos)
			header = append7zUint64(header, uint64(len(spec.packSizes)))
			header = append(header, 0x09)
			for _, size := range spec.packSizes {
				header = append7zUint64(header, size)
			}
			header = append(header, 0x00)
		}
		header = append(header, 0x07, 0x0b)
		header = append7zUint64(header, uint64(len(spec.folders)))
		header = append(header, 0x00)
		for _, folder := range spec.folders {
			header = append7zFolderHeader(header, folder)
		}
		header = append(header, 0x0c)
		for _, folder := range spec.folders {
			for _, size := range folder.unpackSizes {
				header = append7zUint64(header, size)
			}
		}
		definedCRCs := 0
		for _, folder := range spec.folders {
			if folder.crc != nil {
				definedCRCs++
			}
		}
		if definedCRCs > 0 {
			header = append(header, 0x0a)
			if definedCRCs == len(spec.folders) {
				header = append(header, 1)
			} else {
				header = append(header, 0)
				bits := make([]bool, len(spec.folders))
				for i, folder := range spec.folders {
					bits[i] = folder.crc != nil
				}
				header = append7zBoolBits(header, bits)
			}
			for _, folder := range spec.folders {
				if folder.crc != nil {
					var crc [4]byte
					binary.LittleEndian.PutUint32(crc[:], *folder.crc)
					header = append(header, crc[:]...)
				}
			}
		}
		header = append(header, 0x00)
		if spec.substreams {
			header = append(header, 0x08, 0x0d)
			for _, count := range spec.streams {
				header = append7zUint64(header, count)
			}
			header = append(header, 0x09)
			if spec.streamSizesRaw != nil {
				header = append(header, spec.streamSizesRaw...)
			} else {
				for i, count := range spec.streams {
					sizes := spec.streamSizes[i]
					for j := uint64(1); j < count; j++ {
						header = append7zUint64(header, sizes[j-1])
					}
				}
			}
			header = append(header, 0x00)
		}
		header = append(header, 0x00)
	}

	header = append(header, 0x05)
	header = append7zUint64(header, uint64(len(spec.files)))
	hasEmptyStream := false
	for _, file := range spec.files {
		if file.emptyStream {
			hasEmptyStream = true
		}
	}
	if hasEmptyStream {
		bits := make([]bool, len(spec.files))
		for i, file := range spec.files {
			bits[i] = file.emptyStream
		}
		header = append(header, 0x0e)
		header = append7zUint64(header, uint64((len(bits)+7)/8))
		header = append7zBoolBits(header, bits)
	}
	var emptyFiles []bool
	hasEmptyFile := false
	for _, file := range spec.files {
		if file.emptyStream {
			emptyFiles = append(emptyFiles, file.emptyFile)
			if file.emptyFile {
				hasEmptyFile = true
			}
		}
	}
	if hasEmptyFile {
		header = append(header, 0x0f)
		header = append7zUint64(header, uint64((len(emptyFiles)+7)/8))
		header = append7zBoolBits(header, emptyFiles)
	}
	names := []byte{0}
	for _, file := range spec.files {
		for _, unit := range utf16.Encode([]rune(file.name)) {
			names = append(names, byte(unit), byte(unit>>8))
		}
		names = append(names, 0, 0)
	}
	header = append(header, 0x11)
	header = append7zUint64(header, uint64(len(names)))
	header = append(header, names...)
	header = append(header, 0x00, 0x00)

	var startHeader [20]byte
	binary.LittleEndian.PutUint64(startHeader[0:8], uint64(len(spec.packData)))
	binary.LittleEndian.PutUint64(startHeader[8:16], uint64(len(header)))
	binary.LittleEndian.PutUint32(startHeader[16:20], crc32.ChecksumIEEE(header))
	var startCRC [4]byte
	binary.LittleEndian.PutUint32(startCRC[:], crc32.ChecksumIEEE(startHeader[:]))

	archive := []byte{'7', 'z', 0xbc, 0xaf, 0x27, 0x1c, 0x00, 0x04}
	archive = append(archive, startCRC[:]...)
	archive = append(archive, startHeader[:]...)
	archive = append(archive, spec.packData...)
	archive = append(archive, header...)
	return archive
}

func buildNative7zEncodedHeader(innerSpec native7zSpec, method, props []byte, packPos, packSize uint64) ([]byte, []byte) {
	inner := buildNative7z(innerSpec)
	const startHeaderLength = 8 + 4 + 20
	if len(inner) < startHeaderLength+len(innerSpec.packData) {
		panic("inner native 7z fixture is too short")
	}
	encodedHeader := append([]byte(nil), inner[startHeaderLength+len(innerSpec.packData):]...)
	packed := make([]byte, 0, len(innerSpec.packData)+len(encodedHeader))
	packed = append(packed, innerSpec.packData...)
	packed = append(packed, encodedHeader...)

	streams := []byte{0x06}
	streams = append7zUint64(streams, packPos)
	streams = append7zUint64(streams, 1)
	streams = append(streams, 0x09)
	streams = append7zUint64(streams, packSize)
	streams = append(streams, 0x00)
	streams = append(streams, 0x07, 0x0b)
	streams = append7zUint64(streams, 1)
	streams = append(streams, 0x00)
	streams = append7zFolderHeader(streams, native7zFolder{
		coders:      []native7zCoder{{id: method, props: props}},
		unpackSizes: []uint64{uint64(len(encodedHeader))},
	})
	streams = append(streams, 0x0c)
	streams = append7zUint64(streams, uint64(len(encodedHeader)))
	streams = append(streams, 0x00, 0x00)

	header := append([]byte{0x17}, streams...)
	var startHeader [20]byte
	binary.LittleEndian.PutUint64(startHeader[0:8], uint64(len(packed)))
	binary.LittleEndian.PutUint64(startHeader[8:16], uint64(len(header)))
	binary.LittleEndian.PutUint32(startHeader[16:20], crc32.ChecksumIEEE(header))
	var startCRC [4]byte
	binary.LittleEndian.PutUint32(startCRC[:], crc32.ChecksumIEEE(startHeader[:]))

	archive := []byte{'7', 'z', 0xbc, 0xaf, 0x27, 0x1c, 0x00, 0x04}
	archive = append(archive, startCRC[:]...)
	archive = append(archive, startHeader[:]...)
	archive = append(archive, packed...)
	archive = append(archive, header...)
	return archive, encodedHeader
}

func writeNative7zBytes(t *testing.T, path string, data []byte) {
	t.Helper()
	if len(data) < 6 || string(data[:6]) != "7z\xbc\xaf\x27\x1c" {
		t.Fatalf("generated native 7z is invalid: %x", data[:min(6, len(data))])
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
}

func writeNative7z(t *testing.T, path string, spec native7zSpec) {
	t.Helper()
	writeNative7zBytes(t, path, buildNative7z(spec))
}

func nativeSingleMember7z(method, props []byte, member string, payload []byte, crc *uint32) native7zSpec {
	return native7zSpec{
		packData:  payload,
		packSizes: []uint64{uint64(len(payload))},
		folders: []native7zFolder{{
			coders:      []native7zCoder{{id: method, props: props}},
			unpackSizes: []uint64{uint64(len(payload))},
			crc:         crc,
		}},
		files: []native7zFile{{name: member}},
	}
}

func test7zMethod(tag, step byte) []byte {
	return []byte{0xea, 0x7a, tag, step}
}

type test7zStreamTracker struct {
	mu        sync.Mutex
	opens     int
	closes    int
	readBytes int64
}

func (tracker *test7zStreamTracker) recordOpen() {
	tracker.mu.Lock()
	tracker.opens++
	tracker.mu.Unlock()
}

func (tracker *test7zStreamTracker) recordClose() {
	tracker.mu.Lock()
	tracker.closes++
	tracker.mu.Unlock()
}

func (tracker *test7zStreamTracker) recordRead(count int) {
	tracker.mu.Lock()
	tracker.readBytes += int64(count)
	tracker.mu.Unlock()
}

func (tracker *test7zStreamTracker) snapshot() (opens, closes int, readBytes int64) {
	tracker.mu.Lock()
	defer tracker.mu.Unlock()
	return tracker.opens, tracker.closes, tracker.readBytes
}

type test7zTrackedCloser struct {
	tracker *test7zStreamTracker
	reader  io.Reader
	owned   []io.ReadCloser
}

func newTest7zTrackedCloser(tracker *test7zStreamTracker, readers ...io.ReadCloser) *test7zTrackedCloser {
	tracker.recordOpen()
	var reader io.Reader = strings.NewReader("")
	if len(readers) > 0 {
		reader = readers[0]
	}
	return &test7zTrackedCloser{tracker: tracker, reader: reader, owned: readers}
}

func (closer *test7zTrackedCloser) Read(p []byte) (int, error) {
	n, err := closer.reader.Read(p)
	if n > 0 {
		closer.tracker.recordRead(n)
	}
	return n, err
}

func (closer *test7zTrackedCloser) Close() error {
	closer.tracker.recordClose()
	var errs []error
	for _, reader := range closer.owned {
		if err := reader.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

type safeNative7zOpenResult struct {
	opened   *book.Book
	err      error
	panicked any
}

func openNative7zLocationSafely(ctx context.Context, location book.Location) (result safeNative7zOpenResult) {
	defer func() {
		if recovered := recover(); recovered != nil {
			result = safeNative7zOpenResult{panicked: recovered}
		}
	}()
	result.opened, result.err = bookfile.OpenLocation(ctx, location)
	return result
}

func registerRejectingSevenZipDecoder(tag byte) ([]byte, *test7zStreamTracker, error) {
	tracker := &test7zStreamTracker{}
	sentinel := errors.New("synthetic decoder must not run for invalid packed streams")
	method := test7zMethod(tag, 0x01)
	sevenzip.RegisterDecompressor(method, sevenzip.Decompressor(func(_ []byte, _ uint64, readers []io.ReadCloser) (io.ReadCloser, error) {
		tracker.recordOpen()
		for _, reader := range readers {
			if reader != nil {
				_ = reader.Close()
			}
		}
		return nil, sentinel
	}))
	return method, tracker, sentinel
}

func assertMalformedNative7zRejected(t *testing.T, volume, member string, tracker *test7zStreamTracker, sentinel error) {
	t.Helper()
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	result := openNative7zLocationSafely(context.Background(), book.Location{Path: volume, Member: member})
	runtime.ReadMemStats(&after)
	if result.panicked != nil {
		t.Errorf("OpenLocation malformed 7z panicked: %v", result.panicked)
		return
	}
	if result.opened != nil || result.err == nil {
		t.Fatalf("OpenLocation malformed 7z = %+v, %v, want rejection without content", result.opened, result.err)
	}
	if errors.Is(result.err, sentinel) {
		t.Errorf("OpenLocation malformed 7z returned decoder error %v, want rejection before decoder", result.err)
	}
	opens, _, _ := tracker.snapshot()
	if opens != 0 {
		t.Errorf("OpenLocation malformed 7z invoked decoder %d times, want rejection before decoder", opens)
	}
	if errors.Is(result.err, bookfile.ErrInvalidLocation) {
		t.Errorf("OpenLocation malformed 7z error = %v, want archive format failure rather than ErrInvalidLocation", result.err)
	}
	lower := strings.ToLower(result.err.Error())
	if !strings.Contains(lower, "sevenzip") && !strings.Contains(lower, "7-zip") && !strings.Contains(lower, "7z") {
		t.Errorf("OpenLocation malformed 7z error = %q, want a 7z format cause", result.err.Error())
	}
	if delta := after.TotalAlloc - before.TotalAlloc; delta > 16<<20 {
		t.Errorf("OpenLocation malformed 7z allocated %d bytes, want no large allocation", delta)
	}
}

func TestTC01_SevenZipInferredVolumeNamingExactMemberAndLazyIndex(t *testing.T) {
	root := t.TempDir()
	writeLibraryFile(t, root, "ordinary.fb2", fb2Book("Unrelated Physical Book", "physical body"))
	writeLibraryFile(t, root, "186056.fb2", fb2Book("Physical Same Name Book", "physical same body"))
	writeZipMembers(t, filepath.Join(root, "fb2.flibusta.lib.rus.ec.7z.inpx"),
		zipTestEntry{name: "structure.info", data: []byte(sevenZipNoFolderSchema)},
		zipTestEntry{name: "f.fb2-185838-188548.inp", data: tableText(
			defaultSchemaRow("Catalog Author", "Catalog Volume 186056", "", "", "186056", "1", "0", "fb2"),
			defaultSchemaRow("Duplicate Author", "Duplicate Catalog Row", "", "", "186056", "2", "0", "fb2"),
		)},
	)

	dir := newTestDirectory(t, root)
	ctx := context.Background()
	entries := searchCatalog(t, dir, "Catalog Volume 186056")
	if len(entries) != 1 {
		t.Fatalf("lazy search before volume exists = %+v, want one INPX entry", entries)
	}
	entry := entries[0]
	const wantKey = "f.fb2-185838-188548.zip\x00186056.fb2"
	if entry.ID.Key != wantKey {
		t.Fatalf("inferred entry key = %q, want %q", entry.ID.Key, wantKey)
	}
	if entry.Metadata.Title != "Catalog Volume 186056" || !reflect.DeepEqual(entry.Metadata.Authors, []string{"Catalog Author"}) {
		t.Fatalf("INPX metadata = %+v, want first-row catalog metadata", entry.Metadata)
	}
	if results := searchCatalog(t, dir, "Duplicate Catalog Row"); len(results) != 0 {
		t.Fatalf("duplicate nominal key was indexed: %+v", results)
	}
	if results := searchCatalog(t, dir, "Unrelated Physical Book"); len(results) != 0 {
		t.Fatalf("unrelated physical book was indexed: %+v", results)
	}
	if status := dir.Status(); !status.Indexed || !status.INPX || status.BookCount != 1 {
		t.Fatalf("status before volume exists = %+v, want one INPX book", status)
	}

	volume := filepath.Join(root, "f.fb2-185838-188548.7z")
	writeSevenZipFixture(t, volume, fixture7zFlibusta)
	beforeTree := listTree(t, root)
	opened, location, err := dir.OpenWithLocation(ctx, entry.ID)
	if err != nil || opened == nil || opened.Title != "Flibusta Exact 186056" || bookText(opened) != "Exact member body 186056" {
		t.Fatalf("OpenWithLocation(%q) = %+v, %+v, %v, want exact 186056.fb2 contents", entry.ID.Key, opened, location, err)
	}
	wantLocation := book.Location{Path: volume, Member: "186056.fb2"}
	if location != wantLocation || !filepath.IsAbs(location.Path) {
		t.Fatalf("location = %+v, want actual absolute 7z path %+v", location, wantLocation)
	}
	if afterTree := listTree(t, root); !reflect.DeepEqual(afterTree, beforeTree) {
		t.Fatalf("opening 7z member extracted or changed files: before %v, after %v", beforeTree, afterTree)
	}

	if err := os.Remove(volume); err != nil {
		t.Fatal(err)
	}
	if err := dir.Reindex(ctx); err != nil {
		t.Fatal(err)
	}
	afterRemoval := searchCatalog(t, dir, "Catalog Volume 186056")
	if len(afterRemoval) != 1 || afterRemoval[0].ID.Key != wantKey {
		t.Fatalf("entry key after removing volume = %+v, want %q", afterRemoval, wantKey)
	}
	statusBeforeFailure := dir.Status()
	opened, location, err = dir.OpenWithLocation(ctx, entry.ID)
	if opened != nil || location != (book.Location{}) || !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("OpenWithLocation without volume = %+v, %+v, %v, want nil, zero and os.ErrNotExist", opened, location, err)
	}
	if got := dir.Status(); got != statusBeforeFailure {
		t.Fatalf("failed open mutated status: got %+v, want %+v", got, statusBeforeFailure)
	}

	writeSevenZipFixture(t, volume, fixture7zFlibusta)
	if err := dir.Reindex(ctx); err != nil {
		t.Fatal(err)
	}
	afterRestore := searchCatalog(t, dir, "Catalog Volume 186056")
	if len(afterRestore) != 1 || afterRestore[0].ID.Key != wantKey {
		t.Fatalf("entry key after restoring volume = %+v, want %q", afterRestore, wantKey)
	}
	opened, location, err = dir.OpenWithLocation(ctx, entry.ID)
	if err != nil || opened == nil || opened.Title != "Flibusta Exact 186056" || location != wantLocation {
		t.Fatalf("OpenWithLocation after restore = %+v, %+v, %v, want %q at %+v", opened, location, err, "Flibusta Exact 186056", wantLocation)
	}
}

func TestTC02_SevenZipInferredZipPreferenceAndNoFallback(t *testing.T) {
	ctx := context.Background()

	newInferred := func(t *testing.T, title string) (*Directory, Entry, string) {
		t.Helper()
		root := t.TempDir()
		writeSevenZipInferredCatalog(t, root, title)
		writeSevenZipFixture(t, filepath.Join(root, "volume.7z"), fixture7zShared)
		dir := newTestDirectory(t, root)
		entries := searchCatalog(t, dir, title)
		if len(entries) != 1 {
			t.Fatalf("search %q = %+v, want one inferred entry", title, entries)
		}
		return dir, entries[0], root
	}

	t.Run("readable zip wins", func(t *testing.T) {
		dir, entry, root := newInferred(t, "Zip Preference Volume")
		writeZipMembers(t, filepath.Join(root, "volume.zip"),
			zipTestEntry{name: "book.fb2", data: []byte(fb2Book("Zip Volume Book", "Zip volume body"))},
		)
		opened, location, err := dir.OpenWithLocation(ctx, entry.ID)
		if err != nil || opened == nil || opened.Title != "Zip Volume Book" || bookText(opened) != "Zip volume body" {
			t.Fatalf("OpenWithLocation = %+v, %+v, %v, want ZIP contents", opened, location, err)
		}
		want := book.Location{Path: filepath.Join(root, "volume.zip"), Member: "book.fb2"}
		if location != want {
			t.Fatalf("location = %+v, want winning ZIP %+v", location, want)
		}
	})

	t.Run("corrupt zip does not fall back", func(t *testing.T) {
		dir, entry, root := newInferred(t, "Corrupt Zip Volume")
		if err := os.WriteFile(filepath.Join(root, "volume.zip"), []byte("not a zip archive"), 0600); err != nil {
			t.Fatal(err)
		}
		opened, location, err := dir.OpenWithLocation(ctx, entry.ID)
		if opened != nil || location != (book.Location{}) || err == nil {
			t.Fatalf("OpenWithLocation with corrupt ZIP = %+v, %+v, %v, want failure", opened, location, err)
		}
		if !errors.Is(err, zip.ErrFormat) {
			t.Errorf("corrupt ZIP error %v does not preserve zip.ErrFormat", err)
		}
		if !strings.HasPrefix(err.Error(), zip.ErrFormat.Error()) {
			t.Errorf("corrupt ZIP error = %q, want cause %q first", err.Error(), zip.ErrFormat.Error())
		}
		if strings.Contains(err.Error(), "\x00") || strings.HasPrefix(err.Error(), "open library entry") {
			t.Errorf("corrupt ZIP error exposes context or opaque key: %q", err.Error())
		}
	})

	t.Run("zip missing requested member does not fall back", func(t *testing.T) {
		dir, entry, root := newInferred(t, "Zip Missing Member Volume")
		writeZipMembers(t, filepath.Join(root, "volume.zip"),
			zipTestEntry{name: "other.fb2", data: []byte(fb2Book("Other Zip Book", "Other zip body"))},
		)
		opened, location, err := dir.OpenWithLocation(ctx, entry.ID)
		if opened != nil || location != (book.Location{}) ||
			!errors.Is(err, bookfile.ErrArchiveMemberNotFound) || !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("OpenWithLocation with member absent from ZIP = %+v, %+v, %v, want ErrArchiveMemberNotFound and os.ErrNotExist", opened, location, err)
		}
		if !strings.HasPrefix(err.Error(), bookfile.ErrArchiveMemberNotFound.Error()) {
			t.Errorf("missing member error = %q, want sentinel message first", err.Error())
		}
	})

	t.Run("nonregular zip does not fall back", func(t *testing.T) {
		dir, entry, root := newInferred(t, "Nonregular Zip Volume")
		if err := os.Mkdir(filepath.Join(root, "volume.zip"), 0700); err != nil {
			t.Fatal(err)
		}
		opened, location, err := dir.OpenWithLocation(ctx, entry.ID)
		if opened != nil || location != (book.Location{}) || err == nil {
			t.Fatalf("OpenWithLocation with nonregular ZIP = %+v, %+v, %v, want failure", opened, location, err)
		}
	})

	t.Run("symlink zip does not fall back", func(t *testing.T) {
		dir, entry, root := newInferred(t, "Symlink Zip Volume")
		target := filepath.Join(root, "target.zip")
		writeZipMembers(t, target,
			zipTestEntry{name: "book.fb2", data: []byte(fb2Book("Linked Zip Book", "Linked zip body"))},
		)
		if err := os.Symlink(target, filepath.Join(root, "volume.zip")); err != nil {
			t.Fatal(err)
		}
		opened, location, err := dir.OpenWithLocation(ctx, entry.ID)
		if opened != nil || location != (book.Location{}) || err == nil {
			t.Fatalf("OpenWithLocation with symlink ZIP = %+v, %+v, %v, want symlink rejection", opened, location, err)
		}
	})

	t.Run("explicit zip locator does not fall back", func(t *testing.T) {
		root := t.TempDir()
		writeSevenZipFixture(t, filepath.Join(root, "volume.7z"), fixture7zShared)
		writeZipMembers(t, filepath.Join(root, "catalog.inpx"),
			zipTestEntry{name: "structure.info", data: []byte("AUTHOR;TITLE;FILE;EXT;FOLDER")},
			zipTestEntry{name: "catalog.inp", data: tableText(
				inpxRow("Catalog Author", "Explicit Zip Locator", "book", "fb2", "volume.zip"),
			)},
		)
		dir := newTestDirectory(t, root)
		entries := searchCatalog(t, dir, "Explicit Zip Locator")
		if len(entries) != 1 || entries[0].ID.Key != "volume.zip\x00book.fb2" {
			t.Fatalf("explicit locator entries = %+v, want key volume.zip\\x00book.fb2", entries)
		}
		opened, location, err := dir.OpenWithLocation(ctx, entries[0].ID)
		if opened != nil || location != (book.Location{}) || !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("OpenWithLocation explicit missing ZIP = %+v, %+v, %v, want os.ErrNotExist without 7z fallback", opened, location, err)
		}
	})

	t.Run("pre-canceled request returns context error", func(t *testing.T) {
		root := t.TempDir()
		writeSevenZipInferredCatalog(t, root, "Canceled Volume")
		dir := newTestDirectory(t, root)
		entries := searchCatalog(t, dir, "Canceled Volume")
		if len(entries) != 1 {
			t.Fatalf("search canceled fixture = %+v, want one entry", entries)
		}
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		opened, location, err := dir.OpenWithLocation(canceled, entries[0].ID)
		if opened != nil || location != (book.Location{}) || !errors.Is(err, context.Canceled) {
			t.Fatalf("OpenWithLocation canceled = %+v, %+v, %v, want context.Canceled", opened, location, err)
		}
	})
}

func TestTC03_SevenZipExplicitArchiveAndDirectoryFormLocators(t *testing.T) {
	root := t.TempDir()
	collectionPath := filepath.Join(root, "collection.7Z")
	writeSevenZipFixture(t, collectionPath, fixture7zCollection)
	writeLibraryFile(t, root, "portable.7z/standalone.fb2", fb2Book("Portable Directory Standalone", "Portable standalone body"))
	writeZipMembers(t, filepath.Join(root, "catalog.inpx"),
		zipTestEntry{name: "structure.info", data: []byte("AUTHOR;TITLE;FILE;EXT;FOLDER")},
		zipTestEntry{name: "catalog.inp", data: tableText(
			inpxRow("Author A", "Explicit Collection FB2", "books/alpha", "fb2", "collection.7Z"),
			inpxRow("Author E", "Explicit Collection EPUB", "books/embed", "epub", "collection.7Z"),
			inpxRow("Author S", "Portable Directory Standalone", "standalone", "fb2", "portable.7z/"),
			inpxRow("Author W", "Wrong Member Case", "books/ALPHA", "fb2", "collection.7Z"),
			inpxRow("Author D", "Wrong Member Directory", "other/alpha", "fb2", "collection.7Z"),
		)},
	)

	dir := newTestDirectory(t, root)
	ctx := context.Background()

	fb2 := entryByTitle(t, dir, "Explicit Collection FB2", "Explicit Collection FB2")
	if fb2.ID.Key != "collection.7Z\x00books/alpha.fb2" {
		t.Fatalf("explicit FB2 key = %q, want collection.7Z\\x00books/alpha.fb2", fb2.ID.Key)
	}
	opened, location, err := dir.OpenWithLocation(ctx, fb2.ID)
	if err != nil || opened == nil || opened.Title != "Collection Alpha" || bookText(opened) != "Collection alpha body" {
		t.Fatalf("explicit FB2 OpenWithLocation = %+v, %+v, %v, want Collection Alpha", opened, location, err)
	}
	if want := (book.Location{Path: collectionPath, Member: "books/alpha.fb2"}); location != want {
		t.Errorf("explicit FB2 location = %+v, want %+v preserving .7Z spelling", location, want)
	}

	epub := entryByTitle(t, dir, "Explicit Collection EPUB", "Explicit Collection EPUB")
	if epub.ID.Key != "collection.7Z\x00books/embed.epub" {
		t.Fatalf("explicit EPUB key = %q, want collection.7Z\\x00books/embed.epub", epub.ID.Key)
	}
	opened, location, err = dir.OpenWithLocation(ctx, epub.ID)
	if err != nil || opened == nil || opened.Title != "Collection Embed EPUB" || bookText(opened) != "Collection epub body" {
		t.Fatalf("explicit EPUB OpenWithLocation = %+v, %+v, %v, want Collection Embed EPUB", opened, location, err)
	}
	if want := (book.Location{Path: collectionPath, Member: "books/embed.epub"}); location != want {
		t.Errorf("explicit EPUB location = %+v, want %+v", location, want)
	}

	standalone := entryByTitle(t, dir, "Portable Directory Standalone", "Portable Directory Standalone")
	if standalone.ID.Key != "portable.7z/standalone.fb2" {
		t.Fatalf("trailing-slash .7z directory key = %q, want portable.7z/standalone.fb2", standalone.ID.Key)
	}
	opened, location, err = dir.OpenWithLocation(ctx, standalone.ID)
	if err != nil || opened == nil || opened.Title != "Portable Directory Standalone" || bookText(opened) != "Portable standalone body" {
		t.Fatalf("portable directory standalone OpenWithLocation = %+v, %+v, %v, want standalone file", opened, location, err)
	}
	if want := (book.Location{Path: filepath.Join(root, "portable.7z", "standalone.fb2")}); location != want {
		t.Errorf("standalone location = %+v, want %+v", location, want)
	}

	for _, title := range []string{"Wrong Member Case", "Wrong Member Directory"} {
		entry := entryByTitle(t, dir, title, title)
		opened, location, err := dir.OpenWithLocation(ctx, entry.ID)
		if opened != nil || location != (book.Location{}) ||
			!errors.Is(err, bookfile.ErrArchiveMemberNotFound) || !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s OpenWithLocation = %+v, %+v, %v, want ErrArchiveMemberNotFound and os.ErrNotExist", title, opened, location, err)
		}
		if err != nil && (strings.Contains(err.Error(), "\x00") || !strings.HasPrefix(err.Error(), bookfile.ErrArchiveMemberNotFound.Error())) {
			t.Errorf("%s error = %q, want cause-first sentinel without opaque key", title, err.Error())
		}
	}

	t.Run("native 7z containing zip bytes fails with same-stem zip present", func(t *testing.T) {
		fakeRoot := t.TempDir()
		fake7z := filepath.Join(fakeRoot, "fake.7z")
		writeZipMembers(t, fake7z,
			zipTestEntry{name: "book.fb2", data: []byte(fb2Book("ZIP Bytes In Seven Name", "zip bytes body"))},
		)
		writeZipMembers(t, filepath.Join(fakeRoot, "fake.zip"),
			zipTestEntry{name: "book.fb2", data: []byte(fb2Book("Real Same Stem ZIP", "real same stem zip body"))},
		)
		writeZipMembers(t, filepath.Join(fakeRoot, "catalog.inpx"),
			zipTestEntry{name: "structure.info", data: []byte("AUTHOR;TITLE;FILE;EXT;FOLDER")},
			zipTestEntry{name: "catalog.inp", data: tableText(
				inpxRow("Author", "Native SevenZ With Zip Bytes", "book", "fb2", "fake.7z"),
			)},
		)
		fakeDir := newTestDirectory(t, fakeRoot)
		entry := entryByTitle(t, fakeDir, "Native SevenZ With Zip Bytes", "Native SevenZ With Zip Bytes")
		if entry.ID.Key != "fake.7z\x00book.fb2" {
			t.Fatalf("fake 7z entry key = %q, want fake.7z\\x00book.fb2", entry.ID.Key)
		}
		opened, location, err := fakeDir.OpenWithLocation(ctx, entry.ID)
		if opened != nil || location != (book.Location{}) || err == nil {
			t.Fatalf("ZIP bytes in explicit .7z opened as %+v at %+v, %v; want invalid 7z failure", opened, location, err)
		}
		if !strings.Contains(strings.ToLower(err.Error()), "7-zip") {
			t.Errorf("invalid 7z error %q does not expose 7z decoder cause", err.Error())
		}
		if strings.Contains(err.Error(), "\x00") || strings.HasPrefix(err.Error(), "open library entry") {
			t.Errorf("invalid 7z error exposes context or opaque key: %q", err.Error())
		}
		opened, err = bookfile.OpenLocation(ctx, book.Location{Path: fake7z, Member: "book.fb2"})
		if opened != nil || err == nil || errors.Is(err, bookfile.ErrInvalidLocation) {
			t.Fatalf("direct OpenLocation on ZIP bytes named .7z = %+v, %v, want decoder failure rather than ErrInvalidLocation", opened, err)
		}
	})
}

func TestTC04_SevenZipInferredDiagnosticsAndMemberNotFound(t *testing.T) {
	ctx := context.Background()

	t.Run("both inferred candidates absent", func(t *testing.T) {
		root := t.TempDir()
		const deepRel = "library/collection/level-one/level-two/level-three/level-four/level-five/level-six/level-seven/catalog"
		table := deepRel + "/f.fb2-900001-900002.inp"
		writeZipMembers(t, filepath.Join(root, "catalog.inpx"),
			zipTestEntry{name: "structure.info", data: []byte(sevenZipNoFolderSchema)},
			zipTestEntry{name: table, data: tableText(
				defaultSchemaRow("Deep Author", "Deep Absent Volume", "", "", "186056", "1", "0", "fb2"),
			)},
		)
		dir := newTestDirectory(t, root)
		entry := entryByTitle(t, dir, "Deep Absent Volume", "Deep Absent Volume")
		const wantKey = deepRel + "/f.fb2-900001-900002.zip\x00186056.fb2"
		if entry.ID.Key != wantKey {
			t.Fatalf("deep inferred key = %q, want %q", entry.ID.Key, wantKey)
		}
		statusBefore := dir.Status()
		opened, location, err := dir.OpenWithLocation(ctx, entry.ID)
		if opened != nil || location != (book.Location{}) || !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("OpenWithLocation absent candidates = %+v, %+v, %v, want nil, zero and os.ErrNotExist", opened, location, err)
		}
		var pathErr *os.PathError
		if !errors.As(err, &pathErr) {
			t.Fatalf("absent volume error %v does not wrap *os.PathError", err)
		}
		if !strings.HasPrefix(err.Error(), pathErr.Err.Error()) {
			t.Errorf("absent volume error = %q, want filesystem reason %q first", err.Error(), pathErr.Err.Error())
		}
		if strings.HasPrefix(err.Error(), "open library entry") {
			t.Errorf("absent volume error starts with wrapper text: %q", err.Error())
		}
		for _, candidate := range []string{"f.fb2-900001-900002.zip", "f.fb2-900001-900002.7z"} {
			if !strings.Contains(err.Error(), candidate) {
				t.Errorf("absent volume error %q missing candidate name %q", err.Error(), candidate)
			}
		}
		if strings.Contains(err.Error(), "\x00") {
			t.Errorf("absent volume error exposes opaque key: %q", err.Error())
		}
		if got := dir.Status(); got != statusBefore {
			t.Errorf("failed open mutated status: got %+v, want %+v", got, statusBefore)
		}
		entries := searchCatalog(t, dir, "Deep Absent Volume")
		if len(entries) != 1 || entries[0].ID.Key != wantKey {
			t.Errorf("search after failed open = %+v, want unchanged key %q", entries, wantKey)
		}
	})

	t.Run("absent member in valid deep 7z", func(t *testing.T) {
		root := t.TempDir()
		const deepRel = "library/collection/level-one/level-two/level-three/level-four/level-five/level-six/level-seven/catalog"
		volume := filepath.Join(root, filepath.FromSlash(deepRel+"/volume.7z"))
		writeSevenZipFixture(t, volume, fixture7zShared)
		if len(volume) < 120 {
			t.Fatalf("deep fixture path %q is too short to test truncation priority", volume)
		}
		writeZipMembers(t, filepath.Join(root, "catalog.inpx"),
			zipTestEntry{name: "structure.info", data: []byte(sevenZipNoFolderSchema)},
			zipTestEntry{name: deepRel + "/volume.inp", data: tableText(
				defaultSchemaRow("Deep Author", "Missing Exact Member", "", "", "missing", "1", "0", "fb2"),
			)},
		)
		dir := newTestDirectory(t, root)
		entry := entryByTitle(t, dir, "Missing Exact Member", "Missing Exact Member")
		opened, location, err := dir.OpenWithLocation(ctx, entry.ID)
		if opened != nil || location != (book.Location{}) ||
			!errors.Is(err, bookfile.ErrArchiveMemberNotFound) || !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("OpenWithLocation missing member = %+v, %+v, %v, want ErrArchiveMemberNotFound and os.ErrNotExist", opened, location, err)
		}
		if !strings.HasPrefix(err.Error(), bookfile.ErrArchiveMemberNotFound.Error()) {
			t.Errorf("missing member error = %q, want sentinel message %q first", err.Error(), bookfile.ErrArchiveMemberNotFound.Error())
		}
		if !strings.Contains(err.Error(), filepath.Base(volume)) || !strings.Contains(err.Error(), "missing.fb2") {
			t.Errorf("missing member error %q lacks archive/member context", err.Error())
		}
		if strings.Contains(err.Error(), "\x00") {
			t.Errorf("missing member error exposes opaque key: %q", err.Error())
		}
	})

	t.Run("wrapped EPUB decoder cause precedes long internal entry name", func(t *testing.T) {
		root := t.TempDir()
		const deepRel = "library/collection/level-one/level-two/level-three/level-four/level-five/level-six/level-seven/catalog"
		volume := filepath.Join(root, filepath.FromSlash(deepRel+"/broken.7z"))
		writeSevenZipFixture(t, volume, fixture7zBrokenEPUB)
		writeZipMembers(t, filepath.Join(root, "catalog.inpx"),
			zipTestEntry{name: "structure.info", data: []byte(sevenZipNoFolderSchema)},
			zipTestEntry{name: deepRel + "/broken.inp", data: tableText(
				defaultSchemaRow("Deep Author", "Wrapped EPUB Broken", "", "", "broken", "1", "0", "epub"),
			)},
		)
		dir := newTestDirectory(t, root)
		entry := entryByTitle(t, dir, "Wrapped EPUB Broken", "Wrapped EPUB Broken")
		opened, location, err := dir.OpenWithLocation(ctx, entry.ID)
		if opened != nil || location != (book.Location{}) || err == nil {
			t.Fatalf("wrapped EPUB error = %+v, %+v, %v, want failure", opened, location, err)
		}
		var syntaxErr *xml.SyntaxError
		if !errors.As(err, &syntaxErr) {
			t.Fatalf("wrapped EPUB error %v does not preserve *xml.SyntaxError identity", err)
		}
		if cause := syntaxErr.Error(); !strings.HasPrefix(err.Error(), cause) {
			t.Errorf("wrapped EPUB error = %q, want cause %q first", err.Error(), cause)
		}
		for _, fragment := range []string{"package-document-with-a-very-long-internal-name.opf", "broken.epub", filepath.Base(volume)} {
			if !strings.Contains(err.Error(), fragment) {
				t.Errorf("wrapped EPUB error %q lost context %q", err.Error(), fragment)
			}
		}
		if strings.Contains(err.Error(), "\x00") || strings.HasPrefix(err.Error(), "open library entry") {
			t.Errorf("wrapped EPUB error exposes opaque context: %q", err.Error())
		}
	})
}

func TestTC05_SevenZipMemberSelectionAmbiguityAndStandaloneExclusion(t *testing.T) {
	root := t.TempDir()
	regular := filepath.Join(root, "regular.7z")
	writeSevenZipFixture(t, regular, fixture7zShared)
	alternate := filepath.Join(root, "alternate.7z")
	writeSevenZipFixture(t, alternate, fixture7zAlternate)
	duplicate := filepath.Join(root, "duplicate.7z")
	writeSevenZipFixture(t, duplicate, fixture7zDuplicate)
	ctx := context.Background()

	opened, err := bookfile.OpenLocation(ctx, book.Location{Path: regular, Member: "book.fb2"})
	if err != nil || opened == nil || opened.Title != "Seven Volume Book" || bookText(opened) != "Seven volume body" {
		t.Fatalf("OpenLocation regular 7z = %+v, %v, want Seven Volume Book", opened, err)
	}
	if other, err := bookfile.OpenLocation(ctx, book.Location{Path: alternate, Member: "book.fb2"}); err != nil ||
		other == nil || other.Title != "Alternate Volume Book" || bookText(other) != "Alternate volume body" {
		t.Fatalf("OpenLocation alternate 7z = %+v, %v, want Alternate Volume Book", other, err)
	}

	file, err := os.Open(regular)
	if err != nil {
		t.Fatal(err)
	}
	// The location names an existing archive with different contents. Decoding
	// must use the verified caller handle rather than reopening Location.Path.
	opened, err = bookfile.OpenLocationFile(ctx, file, book.Location{Path: alternate, Member: "book.fb2"})
	if err != nil || opened == nil || opened.Title != "Seven Volume Book" || bookText(opened) != "Seven volume body" {
		file.Close()
		t.Fatalf("OpenLocationFile with alternate path = %+v, %v, want caller handle Seven Volume Book", opened, err)
	}
	if _, err := file.Stat(); err != nil {
		file.Close()
		t.Fatalf("OpenLocationFile closed caller-owned file: %v", err)
	}
	var signature [6]byte
	if n, err := file.ReadAt(signature[:], 0); err != nil || n != len(signature) || string(signature[:]) != "7z\xbc\xaf\x27\x1c" {
		file.Close()
		t.Fatalf("caller-owned file unusable after OpenLocationFile: n=%d err=%v bytes=%x", n, err, signature[:n])
	}
	file.Close()

	canceledFile, err := os.Open(regular)
	if err != nil {
		t.Fatal(err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	opened, err = bookfile.OpenLocationFile(canceled, canceledFile, book.Location{Path: regular, Member: "book.fb2"})
	if opened != nil || !errors.Is(err, context.Canceled) {
		canceledFile.Close()
		t.Fatalf("OpenLocationFile canceled = %+v, %v, want context.Canceled", opened, err)
	}
	if _, err := canceledFile.Stat(); err != nil {
		canceledFile.Close()
		t.Fatalf("canceled OpenLocationFile closed caller-owned file: %v", err)
	}
	canceledFile.Close()

	opened, err = bookfile.OpenLocation(ctx, book.Location{Path: duplicate, Member: "one.fb2"})
	if opened != nil || !errors.Is(err, bookfile.ErrArchiveMemberAmbiguous) {
		t.Fatalf("OpenLocation duplicate member = %+v, %v, want ErrArchiveMemberAmbiguous", opened, err)
	}
	if !strings.HasPrefix(err.Error(), bookfile.ErrArchiveMemberAmbiguous.Error()) {
		t.Errorf("ambiguous member error = %q, want sentinel message first", err.Error())
	}

	for _, member := range []string{
		"../one.fb2",
		"./one.fb2",
		"dir//one.fb2",
		"dir/",
		"dir/../one.fb2",
		`dir\one.fb2`,
		"C:one.fb2",
		"one\x00.fb2",
		"one\n.fb2",
		"one.txt",
	} {
		opened, err := bookfile.OpenLocation(ctx, book.Location{Path: regular, Member: member})
		if opened != nil || !errors.Is(err, bookfile.ErrInvalidLocation) {
			t.Errorf("OpenLocation invalid member %q = %+v, %v, want ErrInvalidLocation", member, opened, err)
		}
	}

	for _, filename := range []string{regular, filepath.Join(root, "UPPER.7Z"), filepath.Join(root, "dir", "BOOK.7z")} {
		if got := bookfile.Format(filename); got != "" {
			t.Errorf("Format(%q) = %q, want empty for standalone 7z", filename, got)
		}
	}
	if opened, err := bookfile.Open(regular); opened != nil || err == nil {
		t.Errorf("standalone Open(.7z) = %+v, %v, want unsupported format error", opened, err)
	}
	if metadata, err := bookfile.ReadMetadata(regular); err == nil || !reflect.DeepEqual(metadata, book.Metadata{}) {
		t.Errorf("standalone ReadMetadata(.7z) = %+v, %v, want unsupported format error", metadata, err)
	}
	if opened, err := bookfile.OpenLocation(ctx, book.Location{Path: regular}); opened != nil || err == nil {
		t.Errorf("standalone OpenLocation(.7z) = %+v, %v, want unsupported format error", opened, err)
	}

	fallbackRoot := t.TempDir()
	writeSevenZipFixture(t, filepath.Join(fallbackRoot, "standalone.7z"), fixture7zShared)
	writeLibraryFile(t, fallbackRoot, "plain.fb2", fb2Fixture("Plain Fallback Book", ""))
	dir := newTestDirectory(t, fallbackRoot)
	entries := searchCatalog(t, dir, "plain")
	if len(entries) != 1 || entries[0].ID.Key != "plain.fb2" {
		t.Fatalf("filesystem fallback entries = %+v, want only plain.fb2", entries)
	}
	if results := searchCatalog(t, dir, "Seven Volume Book"); len(results) != 0 {
		t.Fatalf("directory fallback indexed standalone .7z: %+v", results)
	}
	if status := dir.Status(); status.INPX || status.BookCount != 1 {
		t.Fatalf("directory fallback status = %+v, want one non-INPX book", status)
	}
}

func TestTC07_SevenZipPPMdSolidZstandardAndStoredSevenZIPWrapper(t *testing.T) {
	ctx := context.Background()

	t.Run("PPMd member", func(t *testing.T) {
		root := t.TempDir()
		volume := filepath.Join(root, "ppmd.7z")
		writeSevenZipFixture(t, volume, fixture7zPPMd)
		before := listTree(t, root)
		opened, err := bookfile.OpenLocation(ctx, book.Location{Path: volume, Member: "186056.fb2"})
		if err != nil || opened == nil || opened.Title != "PPMd Flibusta Book" || bookText(opened) != "PPMd member body 186056" {
			t.Fatalf("OpenLocation PPMd member = %+v, %v, want PPMd Flibusta Book", opened, err)
		}
		if after := listTree(t, root); !reflect.DeepEqual(after, before) {
			t.Fatalf("opening PPMd member extracted or changed files: before %v, after %v", before, after)
		}
	})

	t.Run("solid Zstandard early member", func(t *testing.T) {
		root := t.TempDir()
		volume := filepath.Join(root, "zstd.7z")
		writeSevenZipFixture(t, volume, fixture7zZstdSolid)
		before := listTree(t, root)
		baseline := runtime.NumGoroutine()
		for attempt := 0; attempt < 3; attempt++ {
			opened, err := bookfile.OpenLocation(ctx, book.Location{Path: volume, Member: "early.fb2"})
			if err != nil || opened == nil || opened.Title != "Zstandard Early Book" || bookText(opened) != "Early zstd body" {
				t.Fatalf("OpenLocation solid Zstandard early member = %+v, %v, want Zstandard Early Book", opened, err)
			}
		}
		deadline := time.Now().Add(2 * time.Second)
		for runtime.NumGoroutine() > baseline+2 && time.Now().Before(deadline) {
			runtime.Gosched()
			time.Sleep(10 * time.Millisecond)
		}
		if got := runtime.NumGoroutine(); got > baseline+2 {
			t.Fatalf("solid Zstandard early reads left blocked workers: goroutines %d -> %d", baseline, got)
		}
		if after := listTree(t, root); !reflect.DeepEqual(after, before) {
			t.Fatalf("opening solid Zstandard member extracted or changed files: before %v, after %v", before, after)
		}
	})

	t.Run("synthetic solid decoder closes without draining later member", func(t *testing.T) {
		tracker := &test7zStreamTracker{}
		method := test7zMethod(0x07, 0x01)
		sevenzip.RegisterDecompressor(method, sevenzip.Decompressor(func(_ []byte, _ uint64, readers []io.ReadCloser) (io.ReadCloser, error) {
			return newTest7zTrackedCloser(tracker, readers...), nil
		}))
		early := []byte(fb2Book("Synthetic Solid Early", "synthetic early solid body"))
		later := []byte(fb2Book("Synthetic Solid Later", "synthetic later solid body must not be drained"))
		root := t.TempDir()
		volume := filepath.Join(root, "synthetic-solid.7z")
		writeNative7z(t, volume, native7zSpec{
			packData:  append(append([]byte{}, early...), later...),
			packSizes: []uint64{uint64(len(early) + len(later))},
			folders: []native7zFolder{{
				coders:      []native7zCoder{{id: method}},
				unpackSizes: []uint64{uint64(len(early) + len(later))},
			}},
			files:       []native7zFile{{name: "early.fb2"}, {name: "later.fb2"}},
			substreams:  true,
			streams:     []uint64{2},
			streamSizes: [][]uint64{{uint64(len(early)), uint64(len(later))}},
		})
		opened, err := bookfile.OpenLocation(ctx, book.Location{Path: volume, Member: "early.fb2"})
		if err != nil || opened == nil || opened.Title != "Synthetic Solid Early" || bookText(opened) != "synthetic early solid body" {
			t.Fatalf("OpenLocation synthetic solid early member = %+v, %v, want Synthetic Solid Early", opened, err)
		}
		opens, closes, readBytes := tracker.snapshot()
		if opens != 1 {
			t.Errorf("solid decoder constructor calls = %d, want 1", opens)
		}
		if readBytes != int64(len(early)) {
			t.Errorf("solid decoder consumed %d bytes, want exactly early member %d bytes before later member", readBytes, len(early))
		}
		if closes != 1 {
			t.Errorf("solid decoder Close calls = %d, want exactly 1 after selected member closes", closes)
		}
	})

	t.Run("ZIP wrapper with stored 7z is not native", func(t *testing.T) {
		root := t.TempDir()
		wrapped := filepath.Join(root, "wrapped.7z")
		writeZipMembers(t, wrapped, zipTestEntry{
			name:   "stored/inner.7z",
			data:   decodeSevenZipFixture(t, fixture7zShared),
			stored: true,
		})
		opened, err := bookfile.OpenLocation(ctx, book.Location{Path: wrapped, Member: "book.fb2"})
		if opened != nil || err == nil {
			t.Fatalf("ZIP wrapper with stored 7z opened as %+v, %v; want non-native 7z failure", opened, err)
		}
		if errors.Is(err, bookfile.ErrInvalidLocation) {
			t.Fatalf("ZIP wrapper error = %v, want decoder/format failure rather than ErrInvalidLocation", err)
		}
		message := strings.ToLower(err.Error())
		if !strings.Contains(message, "7-zip") && !strings.Contains(message, "7z") {
			t.Errorf("ZIP wrapper error %q does not expose a 7z format cause", err.Error())
		}
		if strings.Contains(err.Error(), "\x00") {
			t.Errorf("ZIP wrapper error exposes opaque key: %q", err.Error())
		}
	})
}

func TestTC08_SevenZipDirectoryFlagsAndAlteredPayloadChecksum(t *testing.T) {
	ctx := context.Background()

	t.Run("directory without attributes alone is not a book", func(t *testing.T) {
		root := t.TempDir()
		volume := filepath.Join(root, "directory-only.7z")
		writeSevenZipFixture(t, volume, fixture7zDirectoryOnly)
		opened, err := bookfile.OpenLocation(ctx, book.Location{Path: volume, Member: "same.fb2"})
		if opened != nil || !errors.Is(err, bookfile.ErrArchiveMemberNotFound) || !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("OpenLocation directory-only 7z = %+v, %v, want ErrArchiveMemberNotFound and os.ErrNotExist", opened, err)
		}
		if !strings.HasPrefix(err.Error(), bookfile.ErrArchiveMemberNotFound.Error()) {
			t.Errorf("directory-only error = %q, want sentinel message first", err.Error())
		}
	})

	t.Run("directory and same-named member open regular member", func(t *testing.T) {
		root := t.TempDir()
		volume := filepath.Join(root, "directory-pair.7z")
		writeSevenZipFixture(t, volume, fixture7zDirectoryPair)
		opened, err := bookfile.OpenLocation(ctx, book.Location{Path: volume, Member: "same.fb2"})
		if err != nil || opened == nil || opened.Title != "Directory Pair Book" || bookText(opened) != "Directory pair body" {
			t.Fatalf("OpenLocation directory with same-named member = %+v, %v, want regular member without ambiguity", opened, err)
		}
	})

	t.Run("altered valid XML payload fails checksum", func(t *testing.T) {
		root := t.TempDir()
		volume := filepath.Join(root, "damaged.7z")
		writeSevenZipFixture(t, volume, fixture7zDamagedCopy)
		before := listTree(t, root)
		opened, err := bookfile.OpenLocation(ctx, book.Location{Path: volume, Member: "damaged.fb2"})
		if opened != nil || err == nil {
			t.Fatalf("OpenLocation altered payload = %+v, %v, want checksum failure", opened, err)
		}
		if !strings.Contains(strings.ToLower(err.Error()), "checksum") {
			t.Errorf("altered payload error = %q, want checksum failure cause", err.Error())
		}
		if errors.Is(err, bookfile.ErrInvalidLocation) || errors.Is(err, bookfile.ErrArchiveMemberNotFound) {
			t.Errorf("altered payload error = %v, want decoder checksum failure", err)
		}
		if strings.Contains(err.Error(), "\x00") || strings.HasPrefix(err.Error(), "open library entry") {
			t.Errorf("altered payload error exposes context or opaque key: %q", err.Error())
		}
		if after := listTree(t, root); !reflect.DeepEqual(after, before) {
			t.Fatalf("failed checksum open changed files: before %v, after %v", before, after)
		}
	})

	t.Run("defined zero CRC fails while undefined CRC allows same valid XML", func(t *testing.T) {
		payload := []byte(fb2Book("Digest Boundary Book", "same valid XML payload"))
		if crc32.ChecksumIEEE(payload) == 0 {
			t.Fatal("fixture payload unexpectedly has a zero CRC32")
		}
		root := t.TempDir()
		zeroCRC := uint32(0)
		zeroPath := filepath.Join(root, "zero-crc.7z")
		writeNative7z(t, zeroPath, nativeSingleMember7z([]byte{0x00}, nil, "book.fb2", payload, &zeroCRC))
		opened, err := bookfile.OpenLocation(ctx, book.Location{Path: zeroPath, Member: "book.fb2"})
		if opened != nil || err == nil {
			t.Fatalf("OpenLocation defined zero CRC mismatch = %+v, %v, want checksum failure", opened, err)
		}
		if !strings.Contains(strings.ToLower(err.Error()), "checksum") {
			t.Errorf("defined zero CRC mismatch error = %q, want checksum failure cause", err.Error())
		}
		if errors.Is(err, bookfile.ErrInvalidLocation) || errors.Is(err, bookfile.ErrArchiveMemberNotFound) {
			t.Errorf("defined zero CRC mismatch error = %v, want decoder checksum failure", err)
		}

		undefinedPath := filepath.Join(root, "undefined-crc.7z")
		writeNative7z(t, undefinedPath, nativeSingleMember7z([]byte{0x00}, nil, "book.fb2", payload, nil))
		opened, err = bookfile.OpenLocation(ctx, book.Location{Path: undefinedPath, Member: "book.fb2"})
		if err != nil || opened == nil || opened.Title != "Digest Boundary Book" || bookText(opened) != "same valid XML payload" {
			t.Fatalf("OpenLocation undefined CRC valid XML = %+v, %v, want Digest Boundary Book", opened, err)
		}
	})
}

func TestTC09_SevenZipPPMdMemoryOverflowZeroSubstreamAndMissingStreamTable(t *testing.T) {
	ctx := context.Background()

	t.Run("PPMd memory property near uint32 overflow", func(t *testing.T) {
		// Both values are accepted by the old boundary check, while the pinned
		// allocator's rounded uint32 size wraps small instead of allocating a
		// large heap.
		for _, memory := range []uint32{0xFFFFFFC0, 0xFFFFFFDB} {
			memory := memory
			t.Run(fmt.Sprintf("0x%08X", memory), func(t *testing.T) {
				props := []byte{2, byte(memory), byte(memory >> 8), byte(memory >> 16), byte(memory >> 24)}
				root := t.TempDir()
				volume := filepath.Join(root, fmt.Sprintf("ppmd-overflow-%08x.7z", memory))
				writeNative7z(t, volume, nativeSingleMember7z(
					[]byte{0x03, 0x04, 0x01}, props, "overflow.fb2", []byte{0, 0, 0, 0}, nil,
				))
				var before, after runtime.MemStats
				runtime.GC()
				runtime.ReadMemStats(&before)
				result := openNative7zLocationSafely(ctx, book.Location{Path: volume, Member: "overflow.fb2"})
				runtime.ReadMemStats(&after)
				if result.panicked != nil {
					t.Errorf("OpenLocation PPMd memory 0x%08X panicked: %v", memory, result.panicked)
					return
				}
				if result.opened != nil || result.err == nil {
					t.Fatalf("OpenLocation PPMd memory 0x%08X = %+v, %v, want error and no book", memory, result.opened, result.err)
				}
				if errors.Is(result.err, bookfile.ErrInvalidLocation) {
					t.Errorf("PPMd memory 0x%08X error = %v, want decoder failure rather than ErrInvalidLocation", memory, result.err)
				}
				lower := strings.ToLower(result.err.Error())
				if !strings.Contains(lower, "ppmd") && !strings.Contains(lower, "memory") && !strings.Contains(lower, "size") {
					t.Errorf("PPMd memory 0x%08X error = %q, want actionable decoder size cause", memory, result.err.Error())
				}
				if delta := after.TotalAlloc - before.TotalAlloc; delta > 16<<20 {
					t.Errorf("PPMd memory 0x%08X open allocated %d bytes, want no large allocation", memory, delta)
				}
			})
		}
	})

	t.Run("zero-substream folder before valid members", func(t *testing.T) {
		first := []byte(fb2Book("Zero Folder First", "after empty folder body"))
		second := []byte(fb2Book("Zero Folder Second", "second populated folder body"))
		spacer := []byte("skip")
		packData := append(append(append([]byte{}, spacer...), first...), second...)
		root := t.TempDir()
		volume := filepath.Join(root, "zero-substream.7z")
		writeNative7z(t, volume, native7zSpec{
			packData: packData,
			packSizes: []uint64{
				uint64(len(spacer)),
				uint64(len(first) + len(second)),
			},
			folders: []native7zFolder{
				{
					coders:      []native7zCoder{{id: []byte{0x00}}},
					unpackSizes: []uint64{uint64(len(spacer))},
				},
				{
					coders:      []native7zCoder{{id: []byte{0x00}}},
					unpackSizes: []uint64{uint64(len(first) + len(second))},
				},
			},
			files:       []native7zFile{{name: "after.fb2"}, {name: "second.fb2"}},
			substreams:  true,
			streams:     []uint64{0, 2},
			streamSizes: [][]uint64{{}, {uint64(len(first)), uint64(len(second))}},
		})
		members := []struct {
			member, title, body string
		}{
			{"after.fb2", "Zero Folder First", "after empty folder body"},
			{"second.fb2", "Zero Folder Second", "second populated folder body"},
		}
		for _, want := range members {
			result := openNative7zLocationSafely(ctx, book.Location{Path: volume, Member: want.member})
			if result.panicked != nil {
				t.Errorf("OpenLocation zero-substream %s panicked: %v", want.member, result.panicked)
				continue
			}
			if result.err != nil || result.opened == nil || result.opened.Title != want.title || bookText(result.opened) != want.body {
				t.Errorf("OpenLocation zero-substream %s = %+v, %v, want %q / %q", want.member, result.opened, result.err, want.title, want.body)
			}
		}
	})

	t.Run("missing stream table for nonempty member", func(t *testing.T) {
		root := t.TempDir()
		volume := filepath.Join(root, "missing-stream-table.7z")
		writeNative7z(t, volume, native7zSpec{
			omitStreamsTable: true,
			files:            []native7zFile{{name: "missing-table.fb2"}},
		})
		result := openNative7zLocationSafely(ctx, book.Location{Path: volume, Member: "missing-table.fb2"})
		if result.panicked != nil {
			t.Errorf("OpenLocation missing stream table panicked: %v", result.panicked)
			return
		}
		if result.opened != nil || result.err == nil {
			t.Fatalf("OpenLocation missing stream table = %+v, %v, want error and no book", result.opened, result.err)
		}
		if errors.Is(result.err, bookfile.ErrInvalidLocation) {
			t.Errorf("missing stream table error = %v, want format failure rather than ErrInvalidLocation", result.err)
		}
		lower := strings.ToLower(result.err.Error())
		if !strings.Contains(lower, "sevenzip") && !strings.Contains(lower, "7-zip") && !strings.Contains(lower, "7z") {
			t.Errorf("missing stream table error = %q, want 7z format cause", result.err.Error())
		}
	})

	t.Run("zero coder output", func(t *testing.T) {
		method, tracker, sentinel := registerRejectingSevenZipDecoder(0x40)
		payload := []byte(fb2Book("Never Decoded Zero Output", "zero coder output body"))
		root := t.TempDir()
		volume := filepath.Join(root, "zero-coder-output.7z")
		writeNative7z(t, volume, native7zSpec{
			packData:  payload,
			packSizes: []uint64{uint64(len(payload))},
			folders: []native7zFolder{{
				coders: []native7zCoder{{id: method, in: 1, out: 0, explicitSizes: true}},
			}},
			files: []native7zFile{{name: "zero-output.fb2"}},
		})
		assertMalformedNative7zRejected(t, volume, "zero-output.fb2", tracker, sentinel)
	})

	t.Run("oversized substream count", func(t *testing.T) {
		method, tracker, sentinel := registerRejectingSevenZipDecoder(0x41)
		payload := []byte(fb2Book("Never Decoded Oversized Substreams", "oversized substream body"))
		root := t.TempDir()
		volume := filepath.Join(root, "oversized-substreams.7z")
		writeNative7z(t, volume, native7zSpec{
			packData:  payload,
			packSizes: []uint64{uint64(len(payload))},
			folders: []native7zFolder{{
				coders:      []native7zCoder{{id: method}},
				unpackSizes: []uint64{uint64(len(payload))},
			}},
			files:          []native7zFile{{name: "oversized.fb2"}},
			substreams:     true,
			streams:        []uint64{1 << 62},
			streamSizesRaw: []byte{},
		})
		assertMalformedNative7zRejected(t, volume, "oversized.fb2", tracker, sentinel)
	})

	t.Run("invalid member packed position and size", func(t *testing.T) {
		payload := []byte(fb2Book("Never Decoded Member", "member packed range body"))
		cases := []struct {
			name   string
			tag    byte
			member string
			spec   func(method []byte) native7zSpec
		}{
			{
				name:   "pack position outside packed region",
				tag:    0x42,
				member: "book.fb2",
				spec: func(method []byte) native7zSpec {
					return native7zSpec{
						packData:  payload,
						packPos:   uint64(len(payload)) + 1,
						packSizes: []uint64{uint64(len(payload))},
						folders: []native7zFolder{{
							coders:      []native7zCoder{{id: method}},
							unpackSizes: []uint64{uint64(len(payload))},
						}},
						files: []native7zFile{{name: "book.fb2"}},
					}
				},
			},
			{
				name:   "pack size outside packed region",
				tag:    0x43,
				member: "book.fb2",
				spec: func(method []byte) native7zSpec {
					return native7zSpec{
						packData:  payload,
						packSizes: []uint64{uint64(len(payload)) + 1},
						folders: []native7zFolder{{
							coders:      []native7zCoder{{id: method}},
							unpackSizes: []uint64{uint64(len(payload))},
						}},
						files: []native7zFile{{name: "book.fb2"}},
					}
				},
			},
			{
				name:   "pack position and size wrap",
				tag:    0x44,
				member: "book.fb2",
				spec: func(method []byte) native7zSpec {
					return native7zSpec{
						packData:  payload,
						packPos:   8,
						packSizes: []uint64{^uint64(0) - 7},
						folders: []native7zFolder{{
							coders:      []native7zCoder{{id: method}},
							unpackSizes: []uint64{uint64(len(payload))},
						}},
						files: []native7zFile{{name: "book.fb2"}},
					}
				},
			},
			{
				name:   "cumulative pack sizes wrap folder offset",
				tag:    0x45,
				member: "second.fb2",
				spec: func(method []byte) native7zSpec {
					return native7zSpec{
						packData:  payload,
						packPos:   8,
						packSizes: []uint64{^uint64(0) - 7, uint64(len(payload))},
						folders: []native7zFolder{
							{
								coders:      []native7zCoder{{id: method}},
								unpackSizes: []uint64{uint64(len(payload))},
							},
							{
								coders:      []native7zCoder{{id: method}},
								unpackSizes: []uint64{uint64(len(payload))},
							},
						},
						files: []native7zFile{{name: "first.fb2"}, {name: "second.fb2"}},
					}
				},
			},
		}
		for _, tc := range cases {
			tc := tc
			t.Run(tc.name, func(t *testing.T) {
				method, tracker, sentinel := registerRejectingSevenZipDecoder(tc.tag)
				root := t.TempDir()
				volume := filepath.Join(root, fmt.Sprintf("member-pack-%02x.7z", tc.tag))
				writeNative7z(t, volume, tc.spec(method))
				assertMalformedNative7zRejected(t, volume, tc.member, tracker, sentinel)
			})
		}
	})

	t.Run("invalid encoded header packed position and size", func(t *testing.T) {
		innerPayload := []byte(fb2Book("Encoded Header Inner", "encoded header inner body"))
		innerSpec := native7zSpec{
			packData:  innerPayload,
			packSizes: []uint64{uint64(len(innerPayload))},
			folders: []native7zFolder{{
				coders:      []native7zCoder{{id: []byte{0x00}}},
				unpackSizes: []uint64{uint64(len(innerPayload))},
			}},
			files: []native7zFile{{name: "inner.fb2"}},
		}
		cases := []struct {
			name     string
			tag      byte
			packPos  uint64
			packSize uint64
		}{
			{name: "encoded header pack position outside packed region", tag: 0x46, packPos: 1 << 40, packSize: 16},
			{name: "encoded header pack size outside packed region", tag: 0x47, packPos: 0, packSize: 1 << 40},
			{name: "encoded header pack position and size wrap", tag: 0x48, packPos: 8, packSize: ^uint64(0) - 7},
		}
		for _, tc := range cases {
			tc := tc
			t.Run(tc.name, func(t *testing.T) {
				method, tracker, sentinel := registerRejectingSevenZipDecoder(tc.tag)
				root := t.TempDir()
				volume := filepath.Join(root, fmt.Sprintf("encoded-header-pack-%02x.7z", tc.tag))
				data, _ := buildNative7zEncodedHeader(innerSpec, method, nil, tc.packPos, tc.packSize)
				writeNative7zBytes(t, volume, data)
				assertMalformedNative7zRejected(t, volume, "inner.fb2", tracker, sentinel)
			})
		}

		t.Run("valid encoded header control", func(t *testing.T) {
			method := test7zMethod(0x49, 0x01)
			_, encodedHeader := buildNative7zEncodedHeader(innerSpec, method, nil, 0, 0)
			data, _ := buildNative7zEncodedHeader(innerSpec, method, nil, uint64(len(innerPayload)), uint64(len(encodedHeader)))
			tracker := &test7zStreamTracker{}
			sevenzip.RegisterDecompressor(method, sevenzip.Decompressor(func(_ []byte, _ uint64, readers []io.ReadCloser) (io.ReadCloser, error) {
				tracker.recordOpen()
				for _, reader := range readers {
					if reader != nil {
						_ = reader.Close()
					}
				}
				return io.NopCloser(strings.NewReader(string(encodedHeader))), nil
			}))
			root := t.TempDir()
			volume := filepath.Join(root, "valid-encoded-header.7z")
			writeNative7zBytes(t, volume, data)
			opened, err := bookfile.OpenLocation(ctx, book.Location{Path: volume, Member: "inner.fb2"})
			if err != nil || opened == nil || opened.Title != "Encoded Header Inner" || bookText(opened) != "encoded header inner body" {
				t.Fatalf("OpenLocation valid encoded header = %+v, %v, want Encoded Header Inner", opened, err)
			}
			if opens, _, _ := tracker.snapshot(); opens != 1 {
				t.Errorf("encoded header decoder opens = %d, want 1", opens)
			}
		})
	})
}

func TestTC10_SevenZipTwoStepDecoderInitializationCleanup(t *testing.T) {
	ctx := context.Background()
	variants := []struct {
		name           string
		cancel         bool
		returnCloser   bool
		returnNilError bool
	}{
		{name: "second returns initialized closer and error", returnCloser: true},
		{name: "second returns error without closer", returnCloser: false},
		{name: "second cancels context during initialization", cancel: true, returnCloser: true},
		{name: "second cancels context with initialized closer and nil error", cancel: true, returnCloser: true, returnNilError: true},
	}
	for index, variant := range variants {
		index, variant := index, variant
		t.Run(variant.name, func(t *testing.T) {
			firstTracker := &test7zStreamTracker{}
			secondTracker := &test7zStreamTracker{}
			methodFirst := test7zMethod(0x10+byte(index), 0x01)
			methodSecond := test7zMethod(0x10+byte(index), 0x02)
			sevenzip.RegisterDecompressor(methodFirst, sevenzip.Decompressor(func(_ []byte, _ uint64, readers []io.ReadCloser) (io.ReadCloser, error) {
				return newTest7zTrackedCloser(firstTracker, readers...), nil
			}))
			initErr := errors.New("synthetic second decoder initialization failure")
			openCtx, cancel := context.WithCancel(ctx)
			defer cancel()
			var cancelOnce sync.Once
			sevenzip.RegisterDecompressor(methodSecond, sevenzip.Decompressor(func(_ []byte, _ uint64, readers []io.ReadCloser) (io.ReadCloser, error) {
				if variant.cancel {
					cancelOnce.Do(cancel)
				}
				returnErr := initErr
				if variant.returnNilError {
					returnErr = nil
				}
				if variant.returnCloser {
					return newTest7zTrackedCloser(secondTracker, readers...), returnErr
				}
				secondTracker.recordOpen()
				return nil, returnErr
			}))

			payload := []byte(fb2Book("Chain Should Not Open", "chain initialization failure body"))
			root := t.TempDir()
			volume := filepath.Join(root, fmt.Sprintf("chain-%d.7z", index))
			writeNative7z(t, volume, native7zSpec{
				packData:  payload,
				packSizes: []uint64{uint64(len(payload))},
				folders: []native7zFolder{{
					coders:      []native7zCoder{{id: methodFirst}, {id: methodSecond}},
					unpackSizes: []uint64{uint64(len(payload)), uint64(len(payload))},
				}},
				files: []native7zFile{{name: "chain.fb2"}},
			})

			opened, err := bookfile.OpenLocation(openCtx, book.Location{Path: volume, Member: "chain.fb2"})
			if opened != nil {
				t.Errorf("OpenLocation two-coder chain = %+v, want no content", opened)
			}
			if err == nil {
				t.Fatalf("OpenLocation two-coder chain error = nil, want initialization failure")
			}
			if variant.cancel {
				if !errors.Is(err, context.Canceled) {
					t.Errorf("OpenLocation canceled two-coder chain error = %v, want context.Canceled", err)
				}
			} else if !errors.Is(err, initErr) {
				t.Errorf("OpenLocation two-coder chain error = %v, want primary error %v", err, initErr)
			}
			firstOpens, firstCloses, _ := firstTracker.snapshot()
			secondOpens, secondCloses, _ := secondTracker.snapshot()
			if firstOpens != 1 || firstCloses != 1 {
				t.Errorf("first decoder opens=%d closes=%d, want 1 and 1", firstOpens, firstCloses)
			}
			if secondOpens != 1 {
				t.Errorf("second decoder opens=%d, want 1", secondOpens)
			}
			wantSecondCloses := 1
			if !variant.returnCloser {
				wantSecondCloses = 0
			}
			if secondCloses != wantSecondCloses {
				t.Errorf("second decoder closes=%d, want %d", secondCloses, wantSecondCloses)
			}
		})
	}
}
