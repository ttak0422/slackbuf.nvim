//go:build !darwin

package main

func defaultVault() credentialVault { return nil }
