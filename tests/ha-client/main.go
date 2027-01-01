package main

import (
	"bufio"
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"os"
	"time"
)

func main() {
	if len(os.Args) == 1 {
		time.Sleep(12 * time.Hour)
		return
	}
	var b struct {
		Login   json.RawMessage
		CA      string
		Host    string
		Seconds int
	}
	if json.NewDecoder(bufio.NewReader(os.Stdin)).Decode(&b) != nil {
		panic("invalid probe settings")
	}
	ca := x509.NewCertPool()
	if !ca.AppendCertsFromPEM([]byte(b.CA)) {
		panic("missing CA")
	}
	jar, _ := cookiejar.New(nil)
	c := http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: ca}, DisableKeepAlives: true}, Jar: jar, Timeout: 2300 * time.Millisecond}
	send := func(path string, v []byte) int {
		method := "GET"
		if v != nil {
			method = "POST"
		}
		r, _ := http.NewRequest(method, "https://"+b.Host+":8080/api/"+path, bytes.NewReader(v))
		r.Header.Add("X-KubeRight-Request", "1")
		r.Header.Add("Content-Type", "application/json")
		if path == "v1/recommendations" {
			r.Header.Add("Idempotency-Key", fmt.Sprintf("readiness-%d", time.Now().UnixNano()))
		}
		res, err := c.Do(r)
		if err != nil {
			return 0
		}
		defer res.Body.Close()
		raw, e := io.ReadAll(res.Body)
		if e != nil {
			return -1
		}
		if path == "v1/version" && !bytes.Contains(raw, []byte("0.1.0-rc.19.1")) {
			return -2
		}
		return res.StatusCode
	}
	if code := send("session/login", b.Login); code != 204 {
		panic(fmt.Sprint("login ", code))
	}
	until := time.Now().Add(time.Duration(b.Seconds) * time.Second)
	for n := 0; time.Now().Before(until); n++ {
		ts := time.Now().UnixMilli()
		read := send("v1/version", nil)
		write := 0
		if n%5 == 0 {
			write = send("v1/recommendations", []byte(`{"namespace":"demo-ha","workload":"probe","container":"app","cpuRequestMilli":500,"memoryRequestBytes":536870912,"cpuSamplesMilli":[100,120],"memorySamplesBytes":[200000000,210000000]}`))
		}
		fmt.Println(ts, read, write)
		time.Sleep(300 * time.Millisecond)
	}
	fmt.Println("logout", send("session/logout", []byte("{}")))
}
