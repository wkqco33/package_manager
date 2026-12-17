package cmd

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/wkqco33/wcli"

	"github.com/wkqco33/package_manager/internal/logger"
	"github.com/wkqco33/package_manager/internal/pkg"
	"github.com/wkqco33/package_manager/internal/ui"
)

const defaultSigningKeyPath = "ppm-signing.key"

func newPackageKeygenCommand() *wcli.Command {
	var outPath string
	var force bool

	keygenCmd := &wcli.Command{
		Use:   "keygen",
		Short: "패키지 서명용 Ed25519 키 쌍 생성",
		Long: `Ed25519 키 쌍을 생성합니다. 개인키는 0600 권한 파일로 저장하고, 공개키는
signature_public_key 설정에 넣을 base64 문자열로 출력합니다.`,
		Run: func(ctx *wcli.Context) error {
			if outPath == "" {
				outPath = defaultSigningKeyPath
			}
			if info, statErr := os.Lstat(outPath); statErr == nil {
				if info.Mode()&os.ModeSymlink != 0 {
					return fmt.Errorf("%s는 심볼릭 링크입니다. 다른 경로를 지정하세요", outPath)
				}
				if !force {
					return fmt.Errorf("%s 파일이 이미 있습니다(덮어쓰려면 --force)", outPath)
				}
			} else if !os.IsNotExist(statErr) {
				return statErr
			}
			publicKey, privateKey, err := pkg.GenerateSigningKeyPair()
			if err != nil {
				return err
			}
			if err := writeSecretFile(outPath, privateKey+"\n"); err != nil {
				return fmt.Errorf("개인키를 저장할 수 없습니다: %w", err)
			}
			logger.Success("서명 키를 생성했습니다: %s (0600)", outPath)
			fmt.Println()
			fmt.Printf("  config.yaml에 추가할 공개키:\n\n    signature_public_key: %q\n\n", publicKey)
			logger.Info("릴리스 아카이브 서명: ppm package sign <archive...> --key %s", outPath)
			logger.Warn("개인키 파일은 저장소에 커밋하지 말고 시크릿으로 보관하세요.")
			return nil
		},
	}
	keygenCmd.Flags().StringVar(&outPath, "out", "o", "", "개인키 저장 경로 (기본값: "+defaultSigningKeyPath+")")
	keygenCmd.Flags().BoolVar(&force, "force", "f", false, "기존 개인키 파일 덮어쓰기")
	return keygenCmd
}

// writeSecretFile writes content to a new 0600 file and moves it into place so
// an existing file is never readable with looser permissions in between.
func writeSecretFile(path, content string) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".ppm-key-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() { tmp.Close(); os.Remove(tmpName) }()
	if err := tmp.Chmod(0600); err != nil {
		return err
	}
	if _, err := tmp.WriteString(content); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	// os.Rename cannot replace an existing file on Windows.
	if _, err := os.Lstat(path); err == nil {
		if err := os.Remove(path); err != nil {
			return err
		}
	}
	return os.Rename(tmpName, path)
}

func newPackageSignCommand() *wcli.Command {
	var keyPath string

	signCmd := &wcli.Command{
		Use:   "sign <archive...>",
		Short: "릴리스 아카이브의 .sha256 / .sig 생성",
		Long: `아카이브마다 <archive>.sha256과 <archive>.sig를 생성합니다.
GitHub Release에 두 파일을 함께 업로드하면 require_checksum / require_signature 검증에 사용됩니다.`,
		Run: func(ctx *wcli.Context) error {
			if len(ctx.Args) == 0 {
				return fmt.Errorf("서명할 아카이브 경로를 1개 이상 지정하세요")
			}
			if keyPath == "" {
				keyPath = defaultSigningKeyPath
			}
			keyData, err := os.ReadFile(keyPath)
			if err != nil {
				return fmt.Errorf("개인키를 읽을 수 없습니다(%s): %w", keyPath, err)
			}
			privateKey, err := pkg.ParseSigningKey(string(keyData))
			if err != nil {
				return err
			}
			for _, archivePath := range ctx.Args {
				info, statErr := os.Stat(archivePath)
				if statErr != nil || info.IsDir() {
					return fmt.Errorf("아카이브 파일이 아닙니다: %s", archivePath)
				}
				checksumLine, err := pkg.ChecksumLine(archivePath)
				if err != nil {
					return err
				}
				signature, err := pkg.SignArchive(archivePath, privateKey)
				if err != nil {
					return err
				}
				if err := os.WriteFile(archivePath+".sha256", []byte(checksumLine+"\n"), 0644); err != nil {
					return fmt.Errorf("체크섬 파일을 저장할 수 없습니다: %w", err)
				}
				if err := os.WriteFile(archivePath+".sig", []byte(signature+"\n"), 0644); err != nil {
					return fmt.Errorf("서명 파일을 저장할 수 없습니다: %w", err)
				}
				logger.Success("%s → %s, %s", ui.Path(filepath.Base(archivePath)), filepath.Base(archivePath)+".sha256", filepath.Base(archivePath)+".sig")
			}
			return nil
		},
	}
	signCmd.Flags().StringVar(&keyPath, "key", "k", "", "개인키 파일 경로 (기본값: "+defaultSigningKeyPath+")")
	return signCmd
}
