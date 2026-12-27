// Command healthcheck runs inside the distroless service containers.
package main

import (
	"net/http"
	"os"
	"time"
)

func main() {
	client := http.Client{Timeout: 4 * time.Second}
	if len(os.Args) != 2 {
		os.Exit(2)
	}
	res, err := client.Get("http://127.0.0.1:" + os.Args[1] + "/readyz")
	if err != nil {
		os.Exit(1)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK {
		os.Exit(1)
	}
}
