//go:build windows

package appserver

import (
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// dpapiEncrypt seals plaintext bytes with the current Windows user's DPAPI login credentials.
func dpapiEncrypt(plain []byte) ([]byte, error) {
	if len(plain) == 0 {
		return nil, nil
	}
	var inBlob windows.DataBlob
	inBlob.Size = uint32(len(plain))
	inBlob.Data = &plain[0]

	var outBlob windows.DataBlob
	err := windows.CryptProtectData(&inBlob, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &outBlob)
	if err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(outBlob.Data)))

	out := make([]byte, outBlob.Size)
	copy(out, unsafe.Slice(outBlob.Data, outBlob.Size))
	return out, nil
}

// dpapiDecrypt unseals DPAPI ciphertext produced under the current Windows user profile.
func dpapiDecrypt(enc []byte) ([]byte, error) {
	if len(enc) == 0 {
		return nil, nil
	}
	var inBlob windows.DataBlob
	inBlob.Size = uint32(len(enc))
	inBlob.Data = &enc[0]

	var outBlob windows.DataBlob
	err := windows.CryptUnprotectData(&inBlob, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &outBlob)
	if err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(outBlob.Data)))

	out := make([]byte, outBlob.Size)
	copy(out, unsafe.Slice(outBlob.Data, outBlob.Size))
	return out, nil
}

// decryptElectronSafeStorage migrates keys previously encrypted by Electron's safeStorage (Chromium OSCrypt v10 on Windows).
func decryptElectronSafeStorage(dataDir string, blob []byte) (string, bool) {
	if len(blob) > 3+12+16 && string(blob[:3]) == "v10" {
		localStatePath := filepath.Join(dataDir, "Local State")
		raw, err := os.ReadFile(localStatePath)
		if err == nil {
			var ls struct {
				OSCrypt struct {
					EncryptedKey string `json:"encrypted_key"`
				} `json:"os_crypt"`
			}
			if json.Unmarshal(raw, &ls) == nil && ls.OSCrypt.EncryptedKey != "" {
				encKey, err := base64.StdEncoding.DecodeString(ls.OSCrypt.EncryptedKey)
				if err == nil && len(encKey) > 5 && string(encKey[:5]) == "DPAPI" {
					masterKey, err := dpapiDecrypt(encKey[5:])
					if err == nil {
						block, err := aes.NewCipher(masterKey)
						if err == nil {
							gcm, err := cipher.NewGCM(block)
							if err == nil {
								nonce := blob[3:15]
								ciphertext := blob[15:]
								plain, err := gcm.Open(nil, nonce, ciphertext, nil)
								if err == nil {
									return string(plain), true
								}
							}
						}
					}
				}
			}
		}
	}

	if plain, err := dpapiDecrypt(blob); err == nil {
		return string(plain), true
	}
	return "", false
}

// EncryptKey protects an API key for storage inside settings.json.
func EncryptKey(_ string, plain string) string {
	if plain == "" {
		return ""
	}
	enc, err := dpapiEncrypt([]byte(plain))
	if err != nil {
		return plain
	}
	return "dpapi:" + base64.StdEncoding.EncodeToString(enc)
}

// DecryptKey reads a stored API key, transparently supporting both native DPAPI
// values ("dpapi:") and legacy Chromium/Electron safeStorage entries ("enc:").
func DecryptKey(dataDir string, stored string) string {
	if stored == "" {
		return ""
	}
	if strings.HasPrefix(stored, "dpapi:") {
		raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(stored, "dpapi:"))
		if err != nil {
			return ""
		}
		plain, err := dpapiDecrypt(raw)
		if err != nil {
			return ""
		}
		return string(plain)
	}
	if strings.HasPrefix(stored, "enc:") {
		raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(stored, "enc:"))
		if err != nil {
			return ""
		}
		if plain, ok := decryptElectronSafeStorage(dataDir, raw); ok {
			return plain
		}
		return ""
	}
	return stored
}
