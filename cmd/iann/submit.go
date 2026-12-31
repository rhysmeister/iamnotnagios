package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

const submitUsage = `usage: iann submit [-url URL] [-token T] HOST/SERVICE STATUS [OUTPUT]
  STATUS: 0-3 or OK, WARNING, CRITICAL, UNKNOWN; OUTPUT "-" reads standard input.
  URL and token default to $IANN_URL and $IANN_TOKEN.`

// cmdSubmit sends a passive result to a running IANN (POST /api/v1/results).
func cmdSubmit(args []string) error {
	fs := flag.NewFlagSet("submit", flag.ExitOnError)
	url := fs.String("url", os.Getenv("IANN_URL"), "IANN's address, e.g. https://iann.example.com ($IANN_URL)")
	token := fs.String("token", "", "API token; default $IANN_TOKEN (a results:write token is enough)")
	timeout := fs.Duration("timeout", 30*time.Second, "give up after this long")
	pos := parseFlags(fs, args)
	if *token == "" {
		*token = os.Getenv("IANN_TOKEN")
	}
	if len(pos) < 2 || len(pos) > 3 {
		return errors.New(submitUsage)
	}
	if *url == "" || *token == "" {
		return errors.New("set IANN_URL and IANN_TOKEN (or -url and -token)\n" + submitUsage)
	}
	output := ""
	if len(pos) == 3 {
		output = pos[2]
	}
	if output == "-" {
		b, err := io.ReadAll(io.LimitReader(os.Stdin, 1<<20))
		if err != nil {
			return err
		}
		output = strings.TrimRight(string(b), "\n")
	}
	body, _ := json.Marshal(map[string]any{"key": pos[0], "status": pos[1], "output": output})
	req, err := http.NewRequest(http.MethodPost, strings.TrimRight(*url, "/")+"/api/v1/results", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+*token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{Timeout: *timeout}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var out struct {
		Error   string `json:"error"`
		Results []struct {
			Key, Status string
		} `json:"results"`
	}
	_ = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out)
	if resp.StatusCode != http.StatusOK {
		if out.Error == "" {
			out.Error = resp.Status
		}
		return fmt.Errorf("%s (HTTP %d)", out.Error, resp.StatusCode)
	}
	for _, r := range out.Results {
		fmt.Printf("%s: %s accepted\n", r.Key, r.Status)
	}
	return nil
}
