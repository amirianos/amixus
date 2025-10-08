package main

import (
    "crypto/sha1"
    "encoding/hex"
    "flag"
    "fmt"
    "io"
    "log"
    "net/http"
    "os"
    "path/filepath"
    "time"
)

var cacheDir *string

// Generates a hash for the URL to use as a cache file name
func urlHash(url string) string {
    h := sha1.New()
    h.Write([]byte(url))
    return hex.EncodeToString(h.Sum(nil))
}

// Check if the response is cached; if so, return the cached data
func getCachedResponse(url string) ([]byte, bool) {
    cacheFile := filepath.Join(*cacheDir, urlHash(url))
    data, err := os.ReadFile(cacheFile)
    if err != nil {
        return nil, false
    }
    return data, true
}

// Cache the response to disk
func cacheResponse(url string, data []byte) error {
    cacheFile := filepath.Join(*cacheDir, urlHash(url))
    if err := os.MkdirAll(*cacheDir, 0755); err != nil {
        return err
    }
    return os.WriteFile(cacheFile, data, 0644)
}

// CleanupCache removes old cache files
func cleanupCache() error {
    log.Println("🔧 Starting cache cleanup...")
    files, err := os.ReadDir(*cacheDir)
    if err != nil {
        return err
    }
    
    removedCount := 0
    for _, file := range files {
        if file.IsDir() {
            continue
        }
        
        info, err := file.Info()
        if err != nil {
            continue
        }
        
        if time.Since(info.ModTime()) > 7*24*time.Hour {
            cacheFile := filepath.Join(*cacheDir, file.Name())
            if err := os.Remove(cacheFile); err != nil {
                log.Printf("❌ Failed to remove old cache file %s: %v", file.Name(), err)
            } else {
                removedCount++
                log.Printf("🗑️ Removed old cache file: %s", file.Name())
            }
        }
    }
    log.Printf("✅ Cache cleanup completed. Removed %d old files", removedCount)
    return nil
}

// Extract package name from URL for better logging
func getPackageName(url string) string {
    // Assuming URL pattern like /packages/package_name
    if len(url) > 10 && url[:10] == "/packages/" {
        // Extract package name from URL
        if len(url) > 10 {
            packagePath := url[10:]
            // Take only the first part before any slashes or versions
            for i, char := range packagePath {
                if char == '/' || char == '?' {
                    return packagePath[:i]
                }
            }
            return packagePath
        }
    }
    return "unknown_package"
}

// Handles the proxy request
func handleRequest(w http.ResponseWriter, r *http.Request) {
    startTime := time.Now()
    packageName := getPackageName(r.URL.Path)
    
    log.Printf("📥 REQUEST START | Package: %s | Method: %s | URL: %s", 
        packageName, r.Method, r.URL.String())

    // Only handle GET requests
    if r.Method != http.MethodGet {
        log.Printf("❌ METHOD NOT ALLOWED | Package: %s | Method: %s", packageName, r.Method)
        http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
        return
    }

    // Check if we have a cached response
    if data, found := getCachedResponse(r.URL.String()); found {
        elapsed := time.Since(startTime)
        log.Printf("⚡ CACHE HIT | Package: %s | URL: %s | Time: %v", 
            packageName, r.URL.Path, elapsed)
        w.Header().Set("X-Cache", "HIT")
        w.Write(data)
        return
    }

    log.Printf("🌐 DOWNLOADING | Package: %s | URL: %s", packageName, r.URL.String())

    // Forward request to the target server
    targetURL := "https://pub.dev" + r.URL.String()
    resp, err := http.Get(targetURL)
    if err != nil {
        elapsed := time.Since(startTime)
        log.Printf("💥 DOWNLOAD FAILED | Package: %s | Error: %v | Time: %v", 
            packageName, err, elapsed)
        http.Error(w, "Failed to fetch: "+err.Error(), http.StatusInternalServerError)
        return
    }
    defer resp.Body.Close()

    // Read the response
    data, err := io.ReadAll(resp.Body)
    if err != nil {
        elapsed := time.Since(startTime)
        log.Printf("💥 READ FAILED | Package: %s | Error: %v | Time: %v", 
            packageName, err, elapsed)
        http.Error(w, "Failed to read response: "+err.Error(), http.StatusInternalServerError)
        return
    }

    downloadTime := time.Since(startTime)
    dataSize := len(data)

    // Cache the response ONLY if it's a 200 OK status
    if resp.StatusCode == http.StatusOK {
        if err := cacheResponse(r.URL.String(), data); err != nil {
            log.Printf("⚠️ CACHE FAILED | Package: %s | Error: %v", packageName, err)
        } else {
            log.Printf("💾 CACHE SAVED | Package: %s | Size: %.2f KB | Download Time: %v", 
                packageName, float64(dataSize)/1024, downloadTime)
        }
    } else {
        log.Printf("🚫 NOT CACHED | Package: %s | Status: %d | Size: %.2f KB | Download Time: %v", 
            packageName, resp.StatusCode, float64(dataSize)/1024, downloadTime)
    }

    // Copy headers from the original response
    for key, values := range resp.Header {
        for _, value := range values {
            w.Header().Add(key, value)
        }
    }
    w.Header().Set("X-Cache", "MISS")
    
    // Write response to the client
    w.WriteHeader(resp.StatusCode)
    w.Write(data)

    totalTime := time.Since(startTime)
    log.Printf("✅ REQUEST COMPLETE | Package: %s | Status: %d | Total Time: %v", 
        packageName, resp.StatusCode, totalTime)
}

func main() {
    // Define command-line flags
    cacheDir = flag.String("cachedir", "/opt/cache", "Path to cache data")
    port := flag.String("port", "8060", "Port to listen for incoming requests")
    flag.Parse()

    // Create cache directory if it doesn't exist
    if err := os.MkdirAll(*cacheDir, 0755); err != nil {
        log.Fatalf("💥 FATAL: Failed to create cache directory: %v", err)
    }

    log.Printf("🚀 Starting Pub.dev Proxy Server")
    log.Printf("📍 Port: %s", *port)
    log.Printf("💾 Cache Directory: %s", *cacheDir)

    fmt.Println("🧹 Starting cache cleanup...")
    if err := cleanupCache(); err != nil {
        log.Printf("⚠️ Cache cleanup warning: %v", err)
    }

    http.HandleFunc("/", handleRequest)
    
    log.Printf("👂 Proxy server listening on :%s", *port)
    fmt.Printf("\n✨ Pub.dev Proxy Server is running!\n")
    fmt.Printf("📍 Access at: http://localhost:%s\n", *port)
    fmt.Printf("💾 Cache location: %s\n\n", *cacheDir)
    
    log.Fatal(http.ListenAndServe(":"+*port, nil))
}






