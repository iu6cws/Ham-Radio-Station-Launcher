//go:build !windows

package main

// Solo per provare il codice comune fuori da Windows.

type Processi struct{}

func processi() Processi              { return Processi{} }
func (Processi) di(string) []uint32   { return nil }
func portaDavanti([]uint32) bool      { return false }
func lancia(Destinazione, bool) error { return nil }
func icona(string) string             { return "" }
func cercaProgramma(string) string    { return "" }
func cartellaProgrammi() string       { return "" }
func linguaSistema() string           { return "it" }

var autoProva bool

func autoAttivo() bool              { return autoProva }
func impostaAuto(acceso bool) error { autoProva = acceso; return nil }
