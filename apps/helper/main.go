// The helper between StreamLib and the Radarr and Sonarr at home.
//
//	streamlib-helper              stays on and passes on what is asked
//	streamlib-helper install URL  starts it with this Mac, from now on
//	streamlib-helper remove       stops it and takes it away
package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"
)

// Set by release.sh.
var version = "dev"

const port = "5057"

func main() {
	log.SetFlags(log.LstdFlags)
	var err error
	switch command := append(os.Args[1:], "", ""); command[0] {
	case "install":
		err = install(command[1])
	case "remove":
		err = remove()
	case "":
		err = stay()
	default:
		log.SetFlags(0)
		log.Fatal("Use it as: streamlib-helper [install <address of StreamLib> | remove]")
	}
	if err != nil {
		log.Fatal(err)
	}
}

func stay() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	kept, err := openStore(home())
	if err != nil {
		return err
	}
	if kept.get().Site == "" {
		if err := kept.change(func(c *config) { c.Site = "https://streamlib.tv/" }); err != nil {
			return err
		}
	}
	w := newWorker(kept)
	go w.run(ctx)
	err = (&page{store: kept, worker: w, port: port}).serve(ctx)
	if ctx.Err() != nil {
		return nil
	}
	return err
}
