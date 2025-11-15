package main

import (
	"fmt"
	"net/http"
	"net/http/httputil"
	"net/url"
	"sync"
	"time"
)

func must(err error) {
	if err != nil {
		panic(err)
	}
}

type ReversProxy struct {
	proxy   *httputil.ReverseProxy
	url     string
	lock    sync.Mutex
	healthy bool
}

var (
	server_urls []string
	proxies     []*ReversProxy
)

func initializeProxies() {
	for _, server := range server_urls {
		url, err := url.Parse(server)
		must(err)
		proxies = append(proxies, &ReversProxy{url: server, proxy: httputil.NewSingleHostReverseProxy(url), healthy: true})
	}
}

func getNextProxy() func() http.HandlerFunc {
	cur := 0
	return func() http.HandlerFunc {
		next_proxy := proxies[(cur+1)%len(proxies)]
		cur++
		next_proxy.lock.Lock()
		for healthy := next_proxy.healthy; !healthy; {
			cur++
			next_proxy.lock.Unlock()
			next_proxy = proxies[(cur)%len(proxies)]
			next_proxy.lock.Lock()
		}
		next_proxy.lock.Unlock()
		fmt.Println("forwarding request to ", next_proxy.url)
		return http.HandlerFunc(next_proxy.proxy.ServeHTTP)
	}
}

var nextProxy func() http.HandlerFunc

type LoadBalancer struct{}

func (LoadBalancer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	nextProxy().ServeHTTP(w, r)
}

func ping(url string) bool {
	res, err := http.Get(url + "/health-check")
	if err != nil {
		fmt.Println("error while pinging server ", url, ": ", err)
		return false
	}
	return res.StatusCode >= 200 && res.StatusCode < 300
}

func main() {
	server_urls = []string{
		"http://localhost:8000",
		"http://localhost:8001",
	}
	initializeProxies()
	nextProxy = getNextProxy()
	fmt.Println("Listening on port 9000!")

	server := http.Server{
		Addr:    ":9000",
		Handler: LoadBalancer{},
	}
	go func() {
		for {
			for i := range proxies {
				proxy := proxies[i]
				proxy.lock.Lock()
				if !ping(proxy.url) {
					fmt.Println("server", proxy.url, " unhealthy!")
					proxy.healthy = false
				} else {
					proxy.healthy = true
				}
				proxy.lock.Unlock()
			}
			time.Sleep(time.Duration(5 * time.Second))
		}
	}()

	server.ListenAndServe()
}
