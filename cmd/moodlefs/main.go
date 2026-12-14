// Command moodlefs mounts your Moodle courses as a read-only filesystem.
package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/hanwen/go-fuse/v2/fs"
	"github.com/hanwen/go-fuse/v2/fuse"

	"moodlefs/internal/auth"
	"moodlefs/internal/moodle"
	"moodlefs/internal/vfs"
)

func main() {
	sso := flag.Bool("sso", false, "log in through the site's single sign-on page instead of username/password")
	relogin := flag.Bool("login", false, "ignore the saved login and log in again")
	ttl := flag.Duration("ttl", 5*time.Minute, "how long course listings are cached")
	cacheDir := flag.String("cache", "", "download cache directory (default: user cache dir)")
	debug := flag.Bool("debug", false, "log FUSE traffic")
	daemon := flag.Bool("daemon", false, "log in, then mount in the background and return")
	logFile := flag.String("log", "", "log file in daemon mode (default: moodlefs.log in the cache directory)")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "usage: %s [flags] SITE MOUNTPOINT\n", os.Args[0])
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() != 2 {
		flag.Usage()
		os.Exit(2)
	}
	if *cacheDir == "" {
		base, err := os.UserCacheDir()
		if err != nil {
			log.Fatal(err)
		}
		*cacheDir = filepath.Join(base, "moodlefs")
	}
	if err := os.MkdirAll(*cacheDir, 0o700); err != nil {
		log.Fatal(err)
	}

	site := moodle.NormalizeSite(flag.Arg(0))
	mountpoint := flag.Arg(1)
	store, err := auth.DefaultStore()
	if err != nil {
		log.Fatal(err)
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	token, err := auth.Token(ctx, store, site, *sso, *relogin, bufio.NewReader(os.Stdin), os.Stderr)
	cancel()
	if err != nil {
		log.Fatalf("login: %v", err)
	}

	// Daemon mode: the parent only logs in (it owns the terminal) and starts a
	// detached child, which finds the saved token and does the actual mount.
	const childEnv = "MOODLEFS_DAEMON_CHILD"
	isChild := os.Getenv(childEnv) == "1"
	if *daemon && !isChild {
		runDaemon(childEnv, *logFile, *cacheDir, mountpoint)
		return
	}
	var ready *os.File
	if isChild {
		ready = os.NewFile(3, "ready")
	}
	report := func(msg string) {
		if ready != nil {
			ready.WriteString(msg)
			ready.Close()
		}
	}

	p := vfs.NewProvider(moodle.NewClient(site, token), *ttl, *cacheDir)
	timeout := time.Minute
	server, err := fs.Mount(mountpoint, vfs.NewRoot(p), &fs.Options{
		EntryTimeout: &timeout,
		AttrTimeout:  &timeout,
		MountOptions: fuse.MountOptions{
			FsName:  "moodlefs",
			Name:    "moodlefs",
			Debug:   *debug,
			Options: []string{"ro"},
		},
	})
	if err != nil {
		report("mount: " + err.Error())
		log.Fatalf("mount: %v", err)
	}
	log.Printf("mounted on %s (read-only); unmount with fusermount -u", mountpoint)
	report("ok")

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	go func() { <-sig; server.Unmount() }()
	server.Wait()
}

// runDaemon re-executes the program detached from the terminal and waits for
// it to report whether the mount succeeded.
func runDaemon(childEnv, logPath, cacheDir, mountpoint string) {
	if logPath == "" {
		logPath = filepath.Join(cacheDir, "moodlefs.log")
	}
	exe, err := os.Executable()
	if err != nil {
		log.Fatal(err)
	}
	lf, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		log.Fatal(err)
	}
	devnull, err := os.Open(os.DevNull)
	if err != nil {
		log.Fatal(err)
	}
	r, w, err := os.Pipe()
	if err != nil {
		log.Fatal(err)
	}
	cmd := exec.Command(exe, os.Args[1:]...)
	cmd.Env = append(os.Environ(), childEnv+"=1")
	cmd.Stdin, cmd.Stdout, cmd.Stderr = devnull, lf, lf
	cmd.ExtraFiles = []*os.File{w} // becomes fd 3 in the child
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		log.Fatalf("daemon: %v", err)
	}
	w.Close()
	buf := make([]byte, 1024)
	n, _ := r.Read(buf) // EOF with no data means the child died early
	if msg := strings.TrimSpace(string(buf[:n])); msg != "ok" {
		if msg == "" {
			msg = "daemon exited before mounting"
		}
		log.Fatalf("%s (see %s)", msg, logPath)
	}
	fmt.Fprintf(os.Stderr, "moodlefs running in background (pid %d, log %s); unmount with fusermount -u %s\n", cmd.Process.Pid, logPath, mountpoint)
	cmd.Process.Release()
}
