// Command moodlefs mounts your Moodle courses as a read-only filesystem.
package main

import (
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

	"moodlefs/internal/moodle"
	"moodlefs/internal/vfs"
)

func main() {
	siteURL := flag.String("url", os.Getenv("MOODLE_URL"), "Moodle site URL (or $MOODLE_URL)")
	token := flag.String("token", os.Getenv("MOODLE_TOKEN"), "web service token (or $MOODLE_TOKEN)")
	ttl := flag.Duration("ttl", 5*time.Minute, "how long course listings are cached")
	cacheDir := flag.String("cache", "", "download cache directory (default: user cache dir)")
	debug := flag.Bool("debug", false, "log FUSE traffic")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "usage: %s [flags] MOUNTPOINT\n", os.Args[0])
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() != 1 || *siteURL == "" || *token == "" {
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

	p := vfs.NewProvider(moodle.NewClient(*siteURL, *token), *ttl, *cacheDir)
	timeout := time.Minute
	server, err := fs.Mount(flag.Arg(0), vfs.NewRoot(p), &fs.Options{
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
	log.Printf("mounted on %s (read-only); unmount with fusermount -u", flag.Arg(0))

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	go func() { <-sig; server.Unmount() }()
	server.Wait()
}
