// Command chronic-refill-reminder is a refill-timing register for an
// independent pharmacy.
//
// On the sale of a maintenance medicine it works out how long the quantity
// dispensed lasts against the regimen it was dispensed against, and puts the
// patient on a worklist shortly before they run out. Where the days of supply
// cannot honestly be worked out — an as-needed medicine, a missing quantity —
// it says so and gives no date, because a wrongly confident run-out date is
// worse than none.
//
// It prepares reminders. It does not send them. There is no outbound network
// connection of any kind in this program: no messaging gateway, no account, no
// telemetry, no update check. A prepared reminder is text plus a link that
// opens the pharmacist's own WhatsApp or messaging app, on their own device,
// with the message typed in for them to read and press send. The worklist
// tracks "prepared" and, separately, "sent" — and only a person can mark
// something sent.
//
// It is a supply-timing tool and nothing else. It gives no medical advice, it
// states no dose to any patient, and it makes no judgement about whether a
// medicine may be dispensed: a prescription requirement is the pharmacist's
// responsibility and this tool neither checks one nor encourages anyone to go
// without one.
//
// It is one binary with nothing outside the Go standard library, it serves a
// small web interface on the loopback address, and it stores everything in one
// plain JSON file on the same machine.
package main

import (
	"embed"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"time"
)

//go:embed web
var webFiles embed.FS

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "address to listen on; loopback only unless you deliberately change it")
	data := flag.String("data", "./chronic-refill-reminder-data.json", "path to the local data file")
	flag.Parse()

	if err := run(*addr, *data); err != nil {
		log.Fatalf("chronic-refill-reminder: %v", err)
	}
}

func run(addr, data string) error {
	store, err := OpenStore(data)
	if err != nil {
		return err
	}

	ui, err := fs.Sub(webFiles, "web")
	if err != nil {
		return fmt.Errorf("could not open the embedded interface: %w", err)
	}

	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("could not listen on %s: %w", addr, err)
	}

	server := &http.Server{
		Handler:           NewServer(store, ui),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}

	// Nothing this program prints names a patient or a medicine. A terminal
	// scrolls back, a log file gets copied and a screen gets photographed, and
	// a line saying that a reminder went to a named person about a named
	// medicine is a disclosure of a health condition. Where a patient has to
	// be referred to at all, it is by their register reference. There is no
	// request log here for the same reason: every useful URL in this tool
	// carries somebody's reference in it.
	out := log.New(os.Stdout, "", 0)
	out.Printf("Chronic refill reminder")
	out.Printf("  open      http://%s", listener.Addr().String())
	out.Printf("  data file %s  (owner-only; health data — see the README)", store.Path())
	out.Printf("  offline   nothing is sent anywhere; reminders are prepared for you to send. Stop with Ctrl-C")

	if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
