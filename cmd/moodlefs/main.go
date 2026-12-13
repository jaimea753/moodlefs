// Command moodlefs mounts your Moodle courses as a read-only filesystem.
package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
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
		log.Fatalf("mount: %v", err)
	}
	log.Printf("mounted on %s (read-only); unmount with fusermount -u", mountpoint)

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	go func() { <-sig; server.Unmount() }()
	server.Wait()
}
