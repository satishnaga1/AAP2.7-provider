// Command mockaap serves the mock AAP. See package server.
package main

import (
	"log"
	"net/http"
	"time"

	"github.com/rajesh144254/provider-aap/test/mockaap/server"
)

func main() {
	srv := &http.Server{Addr: ":8080", Handler: server.New(2 * time.Second), ReadHeaderTimeout: 5 * time.Second}
	log.Print("mock AAP listening on :8080")
	log.Fatal(srv.ListenAndServe())
}
