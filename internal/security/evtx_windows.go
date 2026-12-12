//go:build windows

package security

import (
	"context"
	"errors"
	"fmt"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	ChannelSecurity            = "Security"
	ChannelRdpCoreTS           = "Microsoft-Windows-RemoteDesktopServices-RdpCoreTS/Operational"
	ChannelLocalSessionManager = "Microsoft-Windows-TerminalServices-LocalSessionManager/Operational"

	evtQueryChannelPath             = 0x1
	evtQueryReverseDirection        = 0x200
	evtQueryTolerateQueryErrors     = 0x1000
	evtSubscribeToFutureEvents      = 0x1
	evtSubscribeTolerateQueryErrors = 0x1000
	evtRenderEventXML               = 0x1

	errInsufficientBuffer syscall.Errno = 122
	errNoMoreItems        syscall.Errno = 259
)

var (
	modWevtapi       = windows.NewLazySystemDLL("wevtapi.dll")
	procEvtQuery     = modWevtapi.NewProc("EvtQuery")
	procEvtSubscribe = modWevtapi.NewProc("EvtSubscribe")
	procEvtNext      = modWevtapi.NewProc("EvtNext")
	procEvtRender    = modWevtapi.NewProc("EvtRender")
	procEvtClose     = modWevtapi.NewProc("EvtClose")
)

// QueryEventsXML reads up to maxEvents rendered XML strings from a Windows Event Log channel
// using native wevtapi.dll (zero PowerShell subprocesses).
func QueryEventsXML(channel, xpath string, maxEvents int, reverse bool) ([]string, error) {
	if maxEvents <= 0 {
		maxEvents = 100
	}
	chPtr, err := windows.UTF16PtrFromString(channel)
	if err != nil {
		return nil, err
	}
	qPtr, err := windows.UTF16PtrFromString(xpath)
	if err != nil {
		return nil, err
	}

	flags := uint32(evtQueryChannelPath | evtQueryTolerateQueryErrors)
	if reverse {
		flags |= evtQueryReverseDirection
	}

	r1, _, callErr := procEvtQuery.Call(
		0,
		uintptr(unsafe.Pointer(chPtr)),
		uintptr(unsafe.Pointer(qPtr)),
		uintptr(flags),
	)
	if r1 == 0 {
		if callErr != nil && callErr != syscall.Errno(0) {
			return nil, fmt.Errorf("EvtQuery(%s) 失败: %w", channel, callErr)
		}
		return nil, fmt.Errorf("EvtQuery(%s) 失败", channel)
	}
	queryHandle := windows.Handle(r1)
	defer procEvtClose.Call(uintptr(queryHandle))

	results := make([]string, 0, min(maxEvents, 64))
	batch := make([]windows.Handle, 32)
	renderBuf := make([]uint16, 4096)

	for len(results) < maxEvents {
		want := min(len(batch), maxEvents-len(results))
		var returned uint32
		ok, _, nextErr := procEvtNext.Call(
			uintptr(queryHandle),
			uintptr(want),
			uintptr(unsafe.Pointer(&batch[0])),
			uintptr(2000), // 2s timeout
			0,
			uintptr(unsafe.Pointer(&returned)),
		)
		if ok == 0 {
			if errors.Is(nextErr, errNoMoreItems) {
				break
			}
			// Stop cleanly on any read completion error
			break
		}
		if returned == 0 {
			break
		}
		for i := uint32(0); i < returned; i++ {
			evHandle := batch[i]
			xmlStr, newBuf, renderErr := renderEventXML(evHandle, renderBuf)
			renderBuf = newBuf
			procEvtClose.Call(uintptr(evHandle))
			if renderErr == nil && xmlStr != "" {
				results = append(results, xmlStr)
			}
		}
	}

	return results, nil
}

// SubscribeEventsXML subscribes to future events on a Windows Event Log channel via pull-mode
// EvtSubscribe + SignalEvent (no C callback needed) and blocks until ctx is canceled.
func SubscribeEventsXML(ctx context.Context, channel, xpath string, onXML func(string)) error {
	chPtr, err := windows.UTF16PtrFromString(channel)
	if err != nil {
		return err
	}
	qPtr, err := windows.UTF16PtrFromString(xpath)
	if err != nil {
		return err
	}

	// Manual-reset signal event as required by EvtSubscribe pull subscriptions.
	signalEvent, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return fmt.Errorf("CreateEvent(signal) 失败: %w", err)
	}
	defer windows.CloseHandle(signalEvent)

	stopEvent, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return fmt.Errorf("CreateEvent(stop) 失败: %w", err)
	}
	defer windows.CloseHandle(stopEvent)

	flags := uint32(evtSubscribeToFutureEvents | evtSubscribeTolerateQueryErrors)
	r1, _, callErr := procEvtSubscribe.Call(
		0,
		uintptr(signalEvent),
		uintptr(unsafe.Pointer(chPtr)),
		uintptr(unsafe.Pointer(qPtr)),
		0,
		0,
		0,
		uintptr(flags),
	)
	if r1 == 0 {
		if callErr != nil && callErr != syscall.Errno(0) {
			return fmt.Errorf("EvtSubscribe(%s) 失败: %w", channel, callErr)
		}
		return fmt.Errorf("EvtSubscribe(%s) 失败", channel)
	}
	subHandle := windows.Handle(r1)
	defer procEvtClose.Call(uintptr(subHandle))

	doneCancel := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			_ = windows.SetEvent(stopEvent)
		case <-doneCancel:
		}
	}()
	defer close(doneCancel)

	handles := []windows.Handle{stopEvent, signalEvent}
	batch := make([]windows.Handle, 16)
	renderBuf := make([]uint16, 4096)

	for {
		waitRes, waitErr := windows.WaitForMultipleObjects(handles, false, windows.INFINITE)
		if waitErr != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("WaitForMultipleObjects(%s) 失败: %w", channel, waitErr)
		}
		// index 0 = stopEvent
		if waitRes == windows.WAIT_OBJECT_0 {
			return ctx.Err()
		}
		// Reset BEFORE draining so any event arriving concurrently re-signals cleanly.
		_ = windows.ResetEvent(signalEvent)

		for {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			var returned uint32
			ok, _, _ := procEvtNext.Call(
				uintptr(subHandle),
				uintptr(len(batch)),
				uintptr(unsafe.Pointer(&batch[0])),
				0, // non-blocking drain
				0,
				uintptr(unsafe.Pointer(&returned)),
			)
			if ok == 0 || returned == 0 {
				break
			}
			for i := uint32(0); i < returned; i++ {
				evHandle := batch[i]
				xmlStr, newBuf, renderErr := renderEventXML(evHandle, renderBuf)
				renderBuf = newBuf
				procEvtClose.Call(uintptr(evHandle))
				if renderErr == nil && xmlStr != "" && onXML != nil {
					onXML(xmlStr)
				}
			}
		}
	}
}

func renderEventXML(evHandle windows.Handle, buf []uint16) (string, []uint16, error) {
	if len(buf) == 0 {
		buf = make([]uint16, 4096)
	}
	var used uint32
	var propCount uint32

	ok, _, err := procEvtRender.Call(
		0,
		uintptr(evHandle),
		evtRenderEventXML,
		uintptr(len(buf)*2),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(&used)),
		uintptr(unsafe.Pointer(&propCount)),
	)
	if ok == 0 {
		if !errors.Is(err, errInsufficientBuffer) || used == 0 {
			return "", buf, err
		}
		needUnits := int(used/2) + 2
		if needUnits > 1<<20 { // sanity cap at 2MB XML
			return "", buf, errors.New("event xml too large")
		}
		buf = make([]uint16, needUnits)
		ok, _, err = procEvtRender.Call(
			0,
			uintptr(evHandle),
			evtRenderEventXML,
			uintptr(len(buf)*2),
			uintptr(unsafe.Pointer(&buf[0])),
			uintptr(unsafe.Pointer(&used)),
			uintptr(unsafe.Pointer(&propCount)),
		)
		if ok == 0 {
			return "", buf, err
		}
	}
	nUnits := int(used / 2)
	if nUnits > len(buf) {
		nUnits = len(buf)
	}
	return windows.UTF16ToString(buf[:nUnits]), buf, nil
}
