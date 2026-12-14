package main

import (
	"archive/tar"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/ulikunitz/xz"
)

const (
	debianArmhfURL       = "https://github.com/termux/proot-distro/releases/download/v4.29.0/debian-trixie-arm-pd-v4.29.0.tar.xz"
	debianAarch64URL     = "https://github.com/termux/proot-distro/releases/download/v4.29.0/debian-trixie-aarch64-pd-v4.29.0.tar.xz"
	tailscaleJSONURL     = "https://pkgs.tailscale.com/stable/?mode=json"
	tailscaleArmFallback = "https://pkgs.tailscale.com/stable/tailscale_1.106.5_arm.tgz"
	tailscale64Fallback  = "https://pkgs.tailscale.com/stable/tailscale_1.106.5_arm64.tgz"
	readyMarkerFile      = ".tvlinux_debian_ready_v2"
)

func isArm64() bool {
	return runtime.GOARCH == "arm64"
}

func debianRootfsURL() string {
	if isArm64() {
		return debianAarch64URL
	}
	return debianArmhfURL
}

func archDisplayName() string {
	if isArm64() {
		return "Debian 13 ARM64 (aarch64)"
	}
	return "Debian 13 ARMv7 (armhf)"
}

type Config struct {
	DataDir      string
	NativeLibDir string
	WebDir       string
	ScriptsDir   string
	ListenAddr   string
}

func (c *Config) RootfsDir() string   { return filepath.Join(c.DataDir, "rootfs") }
func (c *Config) TmpDir() string      { return filepath.Join(c.DataDir, "tmp") }
func (c *Config) ShmDir() string      { return filepath.Join(c.DataDir, "shm") }
func (c *Config) RunDir() string      { return filepath.Join(c.DataDir, "run") }
func (c *Config) SharedDir() string   { return filepath.Join(c.DataDir, "shared") }
func (c *Config) FakeProcDir() string { return filepath.Join(c.DataDir, "fakeproc") }
func (c *Config) LibShimDir() string  { return filepath.Join(c.DataDir, "lib") }
func (c *Config) ReadyMarker() string { return filepath.Join(c.RootfsDir(), readyMarkerFile) }

func (c *Config) PrepareHostDirs() error {
	dirs := []string{
		c.RootfsDir(),
		c.TmpDir(),
		c.ShmDir(),
		c.RunDir(),
		filepath.Join(c.RunDir(), "tailscale"),
		filepath.Join(c.RunDir(), "sshd"),
		c.SharedDir(),
		c.FakeProcDir(),
		c.LibShimDir(),
	}
	for _, d := range dirs {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return fmt.Errorf("mkdir %s: %w", d, err)
		}
	}

	// Symlink libtalloc.so.2 -> nativeLibraryDir/libtalloc.so so Termux proot resolves DT_NEEDED cleanly
	tallocTarget := filepath.Join(c.NativeLibDir, "libtalloc.so")
	tallocLink := filepath.Join(c.LibShimDir(), "libtalloc.so.2")
	_ = os.Remove(tallocLink)
	if err := os.Symlink(tallocTarget, tallocLink); err != nil {
		return fmt.Errorf("symlink libtalloc.so.2: %w", err)
	}

	return c.writeFakeProc()
}

func (c *Config) writeFakeProc() error {
	ncpu := runtime.NumCPU()
	if ncpu < 1 {
		ncpu = 4
	}
	var statB strings.Builder
	statB.WriteString("cpu  1000 0 1000 100000 0 0 0 0 0 0\n")
	for i := 0; i < ncpu; i++ {
		fmt.Fprintf(&statB, "cpu%d 250 0 250 25000 0 0 0 0 0 0\n", i)
	}
	statB.WriteString("intr 0\nctxt 10000\nbtime 1734000000\nprocesses 100\nprocs_running 1\nprocs_blocked 0\nsoftirq 0 0 0 0 0 0 0 0 0 0 0\n")

	files := map[string]string{
		"stat":    statB.String(),
		"loadavg": "0.10 0.10 0.10 1/128 1000\n",
		"uptime":  "3600.00 7200.00\n",
		"vmstat":  "nr_free_pages 100000\nnr_active_anon 50000\nnr_inactive_anon 20000\n",
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(c.FakeProcDir(), name), []byte(content), 0o644); err != nil {
			return err
		}
	}
	return nil
}

func (c *Config) SyncRootfsNetworkConfig() {
	etcDir := filepath.Join(c.RootfsDir(), "etc")
	_ = os.MkdirAll(etcDir, 0o755)

	var resolv strings.Builder
	for _, ip := range detectAndroidDNS() {
		fmt.Fprintf(&resolv, "nameserver %s\n", ip)
	}
	_ = os.WriteFile(filepath.Join(etcDir, "resolv.conf"), []byte(resolv.String()), 0o644)

	hostsPath := filepath.Join(etcDir, "hosts")
	if _, err := os.Stat(hostsPath); os.IsNotExist(err) {
		_ = os.WriteFile(hostsPath, []byte("127.0.0.1 localhost tv-linux\n::1 localhost ip6-localhost ip6-loopback\n"), 0o644)
	}
}

func (c *Config) BuildPRootCommand(workdir string, argv ...string) *exec.Cmd {
	prootBin := filepath.Join(c.NativeLibDir, "libproot.so")
	if workdir == "" {
		workdir = "/root"
	}

	args := []string{
		"--link2symlink",
		"--kill-on-exit",
		"-0",
		"-r", c.RootfsDir(),
		"-w", workdir,
		"-b", "/dev",
		"-b", "/dev/urandom:/dev/random",
		"-b", "/proc",
		"-b", "/proc/self/fd:/dev/fd",
		"-b", "/proc/self/fd/0:/dev/stdin",
		"-b", "/proc/self/fd/1:/dev/stdout",
		"-b", "/proc/self/fd/2:/dev/stderr",
		"-b", "/sys",
		"-b", c.TmpDir() + ":/tmp",
		"-b", c.ShmDir() + ":/dev/shm",
		"-b", c.RunDir() + ":/run",
		"-b", c.SharedDir() + ":/mnt/tv",
		"-b", filepath.Join(c.FakeProcDir(), "stat") + ":/proc/stat",
		"-b", filepath.Join(c.FakeProcDir(), "loadavg") + ":/proc/loadavg",
		"-b", filepath.Join(c.FakeProcDir(), "uptime") + ":/proc/uptime",
		"-b", filepath.Join(c.FakeProcDir(), "vmstat") + ":/proc/vmstat",
	}

	if _, err := os.Stat("/sdcard"); err == nil {
		args = append(args, "-b", "/sdcard:/sdcard")
	}

	args = append(args,
		"/usr/bin/env", "-i",
		"HOME=/root",
		"USER=root",
		"LOGNAME=root",
		"TERM=xterm-256color",
		"COLORTERM=truecolor",
		"LANG=C.UTF-8",
		"LC_ALL=C.UTF-8",
		"SHELL=/bin/bash",
		"PATH=/root/.local/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin",
		"TAILSCALE_SOCKET=/run/tailscale/tailscaled.sock",
	)
	args = append(args, argv...)

	cmd := exec.Command(prootBin, args...)
	env := []string{
		"PATH=/system/bin:/system/xbin",
		"PROOT_TMP_DIR=" + c.TmpDir(),
		"PROOT_LOADER=" + filepath.Join(c.NativeLibDir, "libproot_loader.so"),
		"PROOT_NO_SECCOMP=1",
		"LD_LIBRARY_PATH=" + c.LibShimDir() + ":" + c.NativeLibDir,
	}
	loader32 := filepath.Join(c.NativeLibDir, "libproot_loader32.so")
	if _, err := os.Stat(loader32); err == nil {
		env = append(env, "PROOT_LOADER_32="+loader32)
	}
	cmd.Env = env
	return cmd
}

func (c *Config) InstallBundledScripts() error {
	if c.ScriptsDir == "" {
		return nil
	}
	dstBin := filepath.Join(c.RootfsDir(), "usr", "local", "bin")
	dstWorkspace := filepath.Join(c.RootfsDir(), "root", "workspace")
	_ = os.MkdirAll(dstBin, 0o755)
	_ = os.MkdirAll(dstWorkspace, 0o755)

	entries, err := os.ReadDir(c.ScriptsDir)
	if err != nil {
		return fmt.Errorf("read scripts dir: %w", err)
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		src := filepath.Join(c.ScriptsDir, e.Name())
		data, err := os.ReadFile(src)
		if err != nil {
			return err
		}
		if e.Name() == "AGENTS.md" {
			target := filepath.Join(dstWorkspace, "AGENTS.md")
			if _, err := os.Stat(target); os.IsNotExist(err) {
				if err := os.WriteFile(target, data, 0o644); err != nil {
					return err
				}
			}
			continue
		}
		target := filepath.Join(dstBin, e.Name())
		if err := os.WriteFile(target, data, 0o755); err != nil {
			return err
		}
	}
	return nil
}

func downloadWithProgress(client *http.Client, url, dstPath string, logf func(string)) error {
	resp, err := client.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d from %s", resp.StatusCode, url)
	}

	tmpPath := dstPath + ".part"
	out, err := os.Create(tmpPath)
	if err != nil {
		return err
	}
	defer out.Close()

	total := resp.ContentLength
	var downloaded int64
	lastPct := -1
	buf := make([]byte, 64*1024)
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := out.Write(buf[:n]); werr != nil {
				return werr
			}
			downloaded += int64(n)
			if total > 0 {
				pct := int(downloaded * 100 / total)
				if pct != lastPct && (pct%5 == 0 || pct == 100) {
					lastPct = pct
					logf(fmt.Sprintf("\r  [%3d%%] %.1f / %.1f MB", pct, float64(downloaded)/1048576, float64(total)/1048576))
				}
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return rerr
		}
	}
	logf("\r\n")
	if err := out.Close(); err != nil {
		return err
	}
	return os.Rename(tmpPath, dstPath)
}

func extractTarXZRootfs(archivePath, destRoot string, logf func(string)) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()

	xzr, err := xz.NewReader(f)
	if err != nil {
		return fmt.Errorf("xz reader: %w", err)
	}
	tr := tar.NewReader(xzr)

	var count int
	type deferredLink struct {
		target string
		link   string
	}
	var hardlinks []deferredLink

	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("tar read: %w", err)
		}

		// Strip leading top-level directory (e.g. "debian-trixie-aarch64/" or "debian-trixie-arm/")
		cleanName := filepath.Clean(strings.TrimPrefix(hdr.Name, "./"))
		parts := strings.SplitN(cleanName, string(os.PathSeparator), 2)
		if len(parts) < 2 || parts[1] == "" || parts[1] == "." {
			continue
		}
		relPath := parts[1]
		if strings.HasPrefix(relPath, "..") {
			continue
		}

		if relPath == "dev" || strings.HasPrefix(relPath, "dev/") {
			if hdr.Typeflag == tar.TypeDir {
				_ = os.MkdirAll(filepath.Join(destRoot, relPath), 0o755)
			}
			continue
		}

		dst := filepath.Join(destRoot, relPath)
		switch hdr.Typeflag {
		case tar.TypeDir:
			mode := os.FileMode(hdr.Mode)&0o777 | 0o700
			_ = os.MkdirAll(dst, mode)
		case tar.TypeReg, tar.TypeRegA:
			_ = os.MkdirAll(filepath.Dir(dst), 0o755)
			_ = os.Remove(dst)
			mode := os.FileMode(hdr.Mode)&0o777 | 0o600
			out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
			if err != nil {
				return fmt.Errorf("create %s: %w", relPath, err)
			}
			if _, err := io.Copy(out, tr); err != nil {
				out.Close()
				return fmt.Errorf("write %s: %w", relPath, err)
			}
			out.Close()
		case tar.TypeSymlink:
			_ = os.MkdirAll(filepath.Dir(dst), 0o755)
			_ = os.Remove(dst)
			_ = os.Symlink(hdr.Linkname, dst)
		case tar.TypeLink:
			lparts := strings.SplitN(filepath.Clean(strings.TrimPrefix(hdr.Linkname, "./")), string(os.PathSeparator), 2)
			if len(lparts) == 2 {
				hardlinks = append(hardlinks, deferredLink{
					target: filepath.Join(destRoot, lparts[1]),
					link:   dst,
				})
			}
		}

		count++
		if count%1500 == 0 {
			logf(fmt.Sprintf("\r  Extracted %d files...", count))
		}
	}

	for _, hl := range hardlinks {
		_ = os.MkdirAll(filepath.Dir(hl.link), 0o755)
		_ = os.Remove(hl.link)
		if err := os.Link(hl.target, hl.link); err != nil {
			if data, rerr := os.ReadFile(hl.target); rerr == nil {
				_ = os.WriteFile(hl.link, data, 0o755)
			}
		}
	}
	logf(fmt.Sprintf("\r  Extracted %d files.\r\n", count))
	return nil
}

func resolveTailscaleURL(client *http.Client) string {
	fallback := tailscaleArmFallback
	if isArm64() {
		fallback = tailscale64Fallback
	}
	resp, err := client.Get(tailscaleJSONURL)
	if err != nil {
		return fallback
	}
	defer resp.Body.Close()
	var meta struct {
		Tarballs struct {
			Arm   string `json:"arm"`
			Arm64 string `json:"arm64"`
		} `json:"Tarballs"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&meta); err == nil {
		if isArm64() && meta.Tarballs.Arm64 != "" {
			return "https://pkgs.tailscale.com/stable/" + meta.Tarballs.Arm64
		}
		if !isArm64() && meta.Tarballs.Arm != "" {
			return "https://pkgs.tailscale.com/stable/" + meta.Tarballs.Arm
		}
	}
	return fallback
}

func installTailscaleBinaries(client *http.Client, rootfsDir, tmpDir string, logf func(string)) error {
	url := resolveTailscaleURL(client)
	tgzPath := filepath.Join(tmpDir, "tailscale.tgz")
	logf("  Downloading Tailscale...\r\n")
	if err := downloadWithProgress(client, url, tgzPath, logf); err != nil {
		return err
	}
	defer os.Remove(tgzPath)

	f, err := os.Open(tgzPath)
	if err != nil {
		return err
	}
	defer f.Close()

	gzr, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gzr.Close()

	dstBin := filepath.Join(rootfsDir, "usr", "local", "bin")
	_ = os.MkdirAll(dstBin, 0o755)
	tr := tar.NewReader(gzr)
	installed := 0
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		base := filepath.Base(hdr.Name)
		if hdr.Typeflag == tar.TypeReg && (base == "tailscale" || base == "tailscaled") {
			dst := filepath.Join(dstBin, base)
			out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
			if err != nil {
				return err
			}
			if _, err := io.Copy(out, tr); err != nil {
				out.Close()
				return err
			}
			out.Close()
			installed++
		}
	}
	if installed < 2 {
		return fmt.Errorf("expected tailscale and tailscaled in archive, got %d", installed)
	}
	logf("  Tailscale binaries installed.\r\n")
	return nil
}
