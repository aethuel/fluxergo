// fluxer-proxy passes the requests of several programs of one bot on to Fluxer, so that they share the rate limits.
// The programs set rest.Options.API to its address. They send the token along, so only your own may reach it.
package main

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	fluxer "github.com/aethuel/fluxergo"
	"github.com/aethuel/fluxergo/rest"
)

func main() {
	log.SetFlags(0)
	instance := flag.String("instance", cmp.Or(os.Getenv("FLUXER_INSTANCE"), fluxer.DefaultInstance), "address of the instance, also FLUXER_INSTANCE")
	listen := flag.String("listen", "127.0.0.1:"+cmp.Or(os.Getenv("PORT"), "8080"), "where to listen, the port also with PORT")
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	server := &http.Server{Addr: *listen, Handler: rest.Proxy(rest.New(*instance, rest.Anonymous())), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		end, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = server.Shutdown(end) // lets running requests finish
	}()
	log.Printf("passes requests from http://%s on to %s", *listen, *instance)
	if err := server.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}
