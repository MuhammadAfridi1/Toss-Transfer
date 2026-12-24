package main

import (
	"context"
	"errors"
	"io"
)

var errNoBT = errors.New("Bluetooth sharing is not available on Mac. Use Wi-Fi or a hotspot")

func btPaired() ([]btDevice, error) { return nil, errNoBT }

func btDial(context.Context, string) (io.ReadWriteCloser, error) { return nil, errNoBT }

func btListen(func(io.ReadWriteCloser, string)) (func(), error) { return nil, errNoBT }
