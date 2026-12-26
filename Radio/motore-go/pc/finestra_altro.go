//go:build !windows

package main

import "fmt"

func finestra(titolo, url, dati string) bool { return false }
func apriBrowser(url string)                 { fmt.Println("READY " + url) }
func avviso(titolo, testo string)            { fmt.Println(titolo, testo) }
