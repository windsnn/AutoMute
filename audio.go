package main

import (
	"fmt"
	"math"
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

func callCOM(obj uintptr, index int, args ...uintptr) (uintptr, uintptr, error) {
	if obj == 0 {
		return 0, 0, syscall.EINVAL
	}
	pObj := *(***[100]uintptr)(unsafe.Pointer(&obj))
	if pObj == nil {
		return 0, 0, syscall.EINVAL
	}
	pVtbl := *pObj
	if pVtbl == nil {
		return 0, 0, syscall.EINVAL
	}
	var argv [12]uintptr
	if len(args)+1 > len(argv) {
		return 0, 0, syscall.EINVAL
	}
	argv[0] = obj
	copy(argv[1:], args)
	return syscall.SyscallN(pVtbl[index], argv[:1+len(args)]...)
}

func readUTF16Ptr(p *uint16) string {
	if p == nil {
		return ""
	}
	arr := (*[2048]uint16)(unsafe.Pointer(p))
	n := 0
	for n < len(arr) && arr[n] != 0 {
		n++
	}
	return syscall.UTF16ToString(arr[:n])
}

func collectActiveRenderDevices(pEnum uintptr) []uintptr {
	const (
		eRender             = 0
		DEVICE_STATE_ACTIVE = 0x00000001
	)
	var devs []uintptr
	var pCollection uintptr
	hr, _, _ := callCOM(pEnum, 3, eRender, DEVICE_STATE_ACTIVE, uintptr(unsafe.Pointer(&pCollection)))
	if int32(hr) >= 0 && pCollection != 0 {
		var devCount uint32
		if hrCnt, _, _ := callCOM(pCollection, 3, uintptr(unsafe.Pointer(&devCount))); int32(hrCnt) >= 0 && devCount > 0 {
			for i := uint32(0); i < devCount; i++ {
				var pDev uintptr
				if hrItem, _, _ := callCOM(pCollection, 4, uintptr(i), uintptr(unsafe.Pointer(&pDev))); int32(hrItem) >= 0 && pDev != 0 {
					devs = append(devs, pDev)
				}
			}
		}
		callCOM(pCollection, 2)
	}
	if len(devs) > 0 {
		return devs
	}

	var pDev uintptr
	hr, _, _ = callCOM(pEnum, 4, 0, 1, uintptr(unsafe.Pointer(&pDev)))
	if int32(hr) < 0 || pDev == 0 {
		hr, _, _ = callCOM(pEnum, 4, 0, 0, uintptr(unsafe.Pointer(&pDev)))
	}
	if int32(hr) >= 0 && pDev != 0 {
		devs = append(devs, pDev)
	}
	return devs
}

func iterateAllAudioSessions(existingSnap *processSnapshot, fn func(sessionKey string, pid uint32, snap *processSnapshot, pChanVol uintptr, pSimpleVol uintptr)) {
	var pEnum uintptr
	hr, _, _ := procCoCreateInst.Call(
		uintptr(unsafe.Pointer(&CLSID_MMDeviceEnumerator)),
		0,
		1,
		uintptr(unsafe.Pointer(&IID_IMMDeviceEnumerator)),
		uintptr(unsafe.Pointer(&pEnum)),
	)
	if int32(hr) < 0 || pEnum == 0 {
		return
	}
	defer callCOM(pEnum, 2)

	devs := collectActiveRenderDevices(pEnum)
	if len(devs) == 0 {
		return
	}
	defer func() {
		for _, pDev := range devs {
			callCOM(pDev, 2)
		}
	}()

	snap := existingSnap
	if snap == nil {
		s := buildProcessSnapshot()
		snap = &s
	}

	activeKeys := make(map[string]bool)
	enumComplete := true

	for _, pDev := range devs {
		var pMgr uintptr
		hr, _, _ = callCOM(pDev, 3, uintptr(unsafe.Pointer(&IID_IAudioSessionManager2)), 1, 0, uintptr(unsafe.Pointer(&pMgr)))
		if int32(hr) < 0 || pMgr == 0 {
			enumComplete = false
			continue
		}

		var pSessEnum uintptr
		hr, _, _ = callCOM(pMgr, 5, uintptr(unsafe.Pointer(&pSessEnum)))
		if int32(hr) < 0 || pSessEnum == 0 {
			enumComplete = false
			callCOM(pMgr, 2)
			continue
		}

		var count int32
		callCOM(pSessEnum, 3, uintptr(unsafe.Pointer(&count)))
		for i := int32(0); i < count; i++ {
			var pSessCtrl uintptr
			callCOM(pSessEnum, 4, uintptr(i), uintptr(unsafe.Pointer(&pSessCtrl)))
			if pSessCtrl == 0 {
				continue
			}

			var pCtrl2 uintptr
			hr, _, _ = callCOM(pSessCtrl, 0, uintptr(unsafe.Pointer(&IID_IAudioSessionControl2)), uintptr(unsafe.Pointer(&pCtrl2)))
			if int32(hr) < 0 || pCtrl2 == 0 {
				callCOM(pSessCtrl, 2)
				continue
			}
			var pid uint32
			callCOM(pCtrl2, 14, uintptr(unsafe.Pointer(&pid)))

			var pInstId *uint16
			var sessionKey string
			if hrInst, _, _ := callCOM(pCtrl2, 13, uintptr(unsafe.Pointer(&pInstId))); int32(hrInst) >= 0 && pInstId != nil {
				sessionKey = readUTF16Ptr(pInstId)
				procCoTaskMemFree.Call(uintptr(unsafe.Pointer(pInstId)))
			}
			if sessionKey == "" {
				sessionKey = fmt.Sprintf("pid:%d", pid)
			}
			activeKeys[sessionKey] = true

			var pChanVol uintptr
			if hrCV, _, _ := callCOM(pSessCtrl, 0, uintptr(unsafe.Pointer(&IID_IChannelAudioVolume)), uintptr(unsafe.Pointer(&pChanVol))); int32(hrCV) < 0 {
				pChanVol = 0
			}
			var pSimpleVol uintptr
			if hrSV, _, _ := callCOM(pSessCtrl, 0, uintptr(unsafe.Pointer(&IID_ISimpleAudioVolume)), uintptr(unsafe.Pointer(&pSimpleVol))); int32(hrSV) < 0 {
				pSimpleVol = 0
			}

			if pChanVol != 0 || pSimpleVol != 0 {
				fn(sessionKey, pid, snap, pChanVol, pSimpleVol)
			}
			if pChanVol != 0 {
				callCOM(pChanVol, 2)
			}
			if pSimpleVol != 0 {
				callCOM(pSimpleVol, 2)
			}

			callCOM(pCtrl2, 2)
			callCOM(pSessCtrl, 2)
		}

		callCOM(pSessEnum, 2)
		callCOM(pMgr, 2)
	}

	if enumComplete {
		app.pruneStaleSessionStates(activeKeys)
	}
}

func readChannelVolumes(pChanVol uintptr) ([]float32, bool) {
	if pChanVol == 0 {
		return nil, false
	}
	var chCount uint32
	hr, _, _ := callCOM(pChanVol, 3, uintptr(unsafe.Pointer(&chCount)))
	if int32(hr) < 0 || chCount == 0 || chCount > 64 {
		return nil, false
	}
	vols := make([]float32, chCount)
	hr, _, _ = callCOM(pChanVol, 7, uintptr(chCount), uintptr(unsafe.Pointer(&vols[0])))
	if int32(hr) < 0 {
		return nil, false
	}
	return vols, true
}

func writeChannelVolumes(pChanVol uintptr, vols []float32) bool {
	if pChanVol == 0 || len(vols) == 0 {
		return false
	}
	hr, _, _ := callCOM(pChanVol, 6, uintptr(len(vols)), uintptr(unsafe.Pointer(&vols[0])), 0)
	return int32(hr) >= 0
}

func readSimpleMute(pSimpleVol uintptr) (bool, bool) {
	if pSimpleVol == 0 {
		return false, false
	}
	var muted int32
	hr, _, _ := callCOM(pSimpleVol, 6, uintptr(unsafe.Pointer(&muted)))
	if int32(hr) < 0 {
		return false, false
	}
	return muted != 0, true
}

func writeSimpleMute(pSimpleVol uintptr, mute bool) bool {
	if pSimpleVol == 0 {
		return false
	}
	var val uintptr
	if mute {
		val = 1
	}
	hr, _, _ := callCOM(pSimpleVol, 5, val, 0)
	return int32(hr) >= 0
}

func clampFloat64(v, minV, maxV float64) float64 {
	if v < minV {
		return minV
	}
	if v > maxV {
		return maxV
	}
	return v
}

func (a *App) ensureSessionBaseLocked(sessionKey, procName string, currentChannels []float32) []float32 {
	if a.sessionBases == nil {
		a.sessionBases = make(map[string][]float32)
	}
	if a.sessionProc == nil {
		a.sessionProc = make(map[string]string)
	}
	a.sessionProc[sessionKey] = procName

	if existing, ok := a.sessionBases[sessionKey]; ok && len(existing) == len(currentChannels) {
		cp := make([]float32, len(existing))
		copy(cp, existing)
		return cp
	}

	hasNonZero := false
	for _, v := range currentChannels {
		if v > 0.001 {
			hasNonZero = true
			break
		}
	}

	base := make([]float32, len(currentChannels))
	for i, v := range currentChannels {
		if hasNonZero {
			base[i] = float32(clampFloat64(float64(v), 0.0, 1.0))
		} else {
			base[i] = 1.0
		}
	}
	a.sessionBases[sessionKey] = base

	cp := make([]float32, len(base))
	copy(cp, base)
	return cp
}

func (a *App) computeCurrentFactor(sessionKey, procName string, currentChannels []float32) float64 {
	if len(currentChannels) == 0 {
		return 0.0
	}
	a.volMu.Lock()
	base := a.ensureSessionBaseLocked(sessionKey, procName, currentChannels)
	a.volMu.Unlock()

	var ratioSum float64
	var activeCount int
	for i, b := range base {
		if b > 0.001 {
			ratioSum += clampFloat64(float64(currentChannels[i])/float64(b), 0.0, 1.0)
			activeCount++
		}
	}
	if activeCount == 0 {
		return 0.0
	}
	return clampFloat64(ratioSum/float64(activeCount), 0.0, 1.0)
}

func (a *App) computeScaledChannels(sessionKey, procName string, currentChannels []float32, factor float64) []float32 {
	factor = clampFloat64(factor, 0.0, 1.0)
	a.volMu.Lock()
	base := a.ensureSessionBaseLocked(sessionKey, procName, currentChannels)
	a.volMu.Unlock()

	scaled := make([]float32, len(base))
	for i, b := range base {
		scaled[i] = float32(clampFloat64(float64(b)*factor, 0.0, 1.0))
	}
	return scaled
}

func (a *App) deleteSessionBase(sessionKey string) {
	a.volMu.Lock()
	delete(a.sessionBases, sessionKey)
	a.volMu.Unlock()
}

func (a *App) setFallbackMuted(sessionKey, procName string, muted bool) {
	a.volMu.Lock()
	if a.fallbackMuted == nil {
		a.fallbackMuted = make(map[string]bool)
	}
	if a.sessionProc == nil {
		a.sessionProc = make(map[string]string)
	}
	a.sessionProc[sessionKey] = procName
	if muted {
		a.fallbackMuted[sessionKey] = true
	} else {
		delete(a.fallbackMuted, sessionKey)
	}
	a.volMu.Unlock()
}

func (a *App) isFallbackMuted(sessionKey string) bool {
	a.volMu.Lock()
	defer a.volMu.Unlock()
	return a.fallbackMuted[sessionKey]
}

func (a *App) setSessionTouched(sessionKey, procName string, touched bool) {
	a.volMu.Lock()
	if a.touchedSessions == nil {
		a.touchedSessions = make(map[string]string)
	}
	if touched {
		a.touchedSessions[sessionKey] = procName
	} else {
		delete(a.touchedSessions, sessionKey)
	}
	a.volMu.Unlock()
}

func (a *App) isSessionTouchedForProc(sessionKey, procName string) bool {
	a.volMu.Lock()
	p, ok := a.touchedSessions[sessionKey]
	a.volMu.Unlock()
	return ok && p == procName
}

func (a *App) clearSessionStateForProc(procName string) {
	a.volMu.Lock()
	for k, p := range a.sessionProc {
		if p == procName {
			delete(a.sessionBases, k)
			delete(a.fallbackMuted, k)
			delete(a.sessionProc, k)
		}
	}
	for k, p := range a.touchedSessions {
		if p == procName {
			delete(a.touchedSessions, k)
		}
	}
	a.volMu.Unlock()
}

func (a *App) pruneStaleSessionStates(activeKeys map[string]bool) {
	a.volMu.Lock()
	for k := range a.sessionProc {
		if !activeKeys[k] {
			delete(a.sessionProc, k)
			delete(a.sessionBases, k)
			delete(a.fallbackMuted, k)
		}
	}
	for k := range a.sessionBases {
		if !activeKeys[k] {
			delete(a.sessionBases, k)
		}
	}
	for k := range a.fallbackMuted {
		if !activeKeys[k] {
			delete(a.fallbackMuted, k)
		}
	}
	for k := range a.touchedSessions {
		if !activeKeys[k] {
			delete(a.touchedSessions, k)
		}
	}
	a.volMu.Unlock()
}

func (a *App) clearAllSessionStates() {
	a.volMu.Lock()
	a.sessionBases = make(map[string][]float32)
	a.sessionProc = make(map[string]string)
	a.touchedSessions = make(map[string]string)
	a.fallbackMuted = make(map[string]bool)
	a.volMu.Unlock()
}

func (a *App) applyVolumeToSession(sessionKey, targetProc string, pChanVol, pSimpleVol uintptr, targetVol float64) {
	if curCh, ok := readChannelVolumes(pChanVol); ok {
		scaled := a.computeScaledChannels(sessionKey, targetProc, curCh, targetVol)
		if writeChannelVolumes(pChanVol, scaled) {
			if targetVol > 0.001 && a.isFallbackMuted(sessionKey) {
				if writeSimpleMute(pSimpleVol, false) {
					a.setFallbackMuted(sessionKey, targetProc, false)
				}
			}
			if targetVol >= 0.999 {
				a.deleteSessionBase(sessionKey)
				a.setSessionTouched(sessionKey, targetProc, false)
			} else {
				a.setSessionTouched(sessionKey, targetProc, true)
			}
			return
		}
	}

	if pSimpleVol != 0 {
		if targetVol <= 0.001 {
			if muted, ok := readSimpleMute(pSimpleVol); !ok || !muted {
				if writeSimpleMute(pSimpleVol, true) {
					a.setFallbackMuted(sessionKey, targetProc, true)
					a.setSessionTouched(sessionKey, targetProc, true)
				}
			}
		} else if a.isFallbackMuted(sessionKey) {
			if writeSimpleMute(pSimpleVol, false) {
				a.setFallbackMuted(sessionKey, targetProc, false)
				a.setSessionTouched(sessionKey, targetProc, false)
			}
		}
	}
}

func (a *App) setProcessVolumeUnsafe(targetProc string, targetVol float64) {
	targetVol = clampFloat64(targetVol, 0.0, 1.0)
	iterateAllAudioSessions(nil, func(sessionKey string, pid uint32, snap *processSnapshot, pChanVol uintptr, pSimpleVol uintptr) {
		if !snap.isDescendantOf(pid, targetProc) && !a.isSessionTouchedForProc(sessionKey, targetProc) {
			return
		}
		a.applyVolumeToSession(sessionKey, targetProc, pChanVol, pSimpleVol, targetVol)
	})
}

func (a *App) setProcessVolume(targetProc string, targetVol float64) {
	a.audioOpMu.Lock()
	defer a.audioOpMu.Unlock()
	a.setProcessVolumeUnsafe(targetProc, targetVol)
}

func (a *App) isFadeSeqValid(targetProc string, expectedSeq uint64) bool {
	a.fadeMu.Lock()
	valid := a.fadeSeq != nil && a.fadeSeq[targetProc] == expectedSeq
	a.fadeMu.Unlock()
	return valid
}

func (a *App) setProcessVolumeIfSeq(targetProc string, targetVol float64, expectedSeq uint64) bool {
	a.audioOpMu.Lock()
	defer a.audioOpMu.Unlock()
	if !a.isFadeSeqValid(targetProc, expectedSeq) {
		return false
	}
	a.setProcessVolumeUnsafe(targetProc, targetVol)
	return true
}

func (a *App) resetAllChannelVolumes() {
	a.cancelAllFades()
	a.audioOpMu.Lock()
	defer a.audioOpMu.Unlock()

	iterateAllAudioSessions(nil, func(sessionKey string, _ uint32, _ *processSnapshot, pChanVol uintptr, pSimpleVol uintptr) {
		if pChanVol != 0 {
			var chCount uint32
			if hr, _, _ := callCOM(pChanVol, 3, uintptr(unsafe.Pointer(&chCount))); int32(hr) >= 0 && chCount > 0 && chCount <= 64 {
				ones := make([]float32, chCount)
				for i := range ones {
					ones[i] = 1.0
				}
				writeChannelVolumes(pChanVol, ones)
			}
		}
		if pSimpleVol != 0 && a.isFallbackMuted(sessionKey) {
			writeSimpleMute(pSimpleVol, false)
		}
	})
	a.clearAllSessionStates()
}

type fadeSession struct {
	key        string
	pChanVol   uintptr
	pSimpleVol uintptr
}

func (a *App) collectProcessAudioSessions(targetProc string) []fadeSession {
	var sessions []fadeSession
	iterateAllAudioSessions(nil, func(sessionKey string, pid uint32, snap *processSnapshot, pChanVol uintptr, pSimpleVol uintptr) {
		if !snap.isDescendantOf(pid, targetProc) && !a.isSessionTouchedForProc(sessionKey, targetProc) {
			return
		}
		if pChanVol != 0 {
			callCOM(pChanVol, 1)
		}
		if pSimpleVol != 0 {
			callCOM(pSimpleVol, 1)
		}
		sessions = append(sessions, fadeSession{
			key:        sessionKey,
			pChanVol:   pChanVol,
			pSimpleVol: pSimpleVol,
		})
	})
	return sessions
}

func releaseFadeSessions(sessions []fadeSession) {
	for _, s := range sessions {
		if s.pChanVol != 0 {
			callCOM(s.pChanVol, 2)
		}
		if s.pSimpleVol != 0 {
			callCOM(s.pSimpleVol, 2)
		}
	}
}

func (a *App) computeMaxSessionFactor(targetProc string, sessions []fadeSession) float64 {
	var maxFactor float64
	found := false
	for _, s := range sessions {
		if curCh, ok := readChannelVolumes(s.pChanVol); ok {
			factor := a.computeCurrentFactor(s.key, targetProc, curCh)
			if !found || factor > maxFactor {
				maxFactor = factor
				found = true
			}
			continue
		}
		if s.pSimpleVol != 0 {
			factor := 1.0
			if a.isFallbackMuted(s.key) {
				factor = 0.0
			} else if muted, ok := readSimpleMute(s.pSimpleVol); ok && muted {
				factor = 0.0
			}
			if !found || factor > maxFactor {
				maxFactor = factor
				found = true
			}
		}
	}
	return maxFactor
}

func (a *App) applyFadeSessionsIfSeq(targetProc string, targetVol float64, expectedSeq uint64, sessions []fadeSession) bool {
	targetVol = clampFloat64(targetVol, 0.0, 1.0)
	a.audioOpMu.Lock()
	defer a.audioOpMu.Unlock()
	if !a.isFadeSeqValid(targetProc, expectedSeq) {
		return false
	}
	for _, s := range sessions {
		a.applyVolumeToSession(s.key, targetProc, s.pChanVol, s.pSimpleVol, targetVol)
	}
	return true
}

func smoothStep(t float64) float64 {
	if t <= 0.0 {
		return 0.0
	}
	if t >= 1.0 {
		return 1.0
	}
	return t * t * (3.0 - 2.0*t)
}

func (a *App) cancelFade(proc string) {
	a.fadeMu.Lock()
	if a.fadeSeq != nil {
		a.fadeSeq[proc]++
	}
	a.fadeMu.Unlock()
}

func (a *App) cancelAllFades() {
	a.fadeMu.Lock()
	for k := range a.fadeSeq {
		a.fadeSeq[k]++
	}
	a.fadeMu.Unlock()
}

func (a *App) fadeProcess(proc string, targetVol float64, duration time.Duration) {
	if duration <= 0 {
		a.cancelFade(proc)
		a.setProcessVolume(proc, targetVol)
		return
	}
	a.fadeMu.Lock()
	if a.fadeSeq == nil {
		a.fadeSeq = make(map[string]uint64)
	}
	a.fadeSeq[proc]++
	curSeq := a.fadeSeq[proc]
	a.fadeMu.Unlock()

	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()

		hrInit, _, _ := procCoInitialize.Call(0, 0) // COINIT_MULTITHREADED
		if int32(hrInit) >= 0 && hrInit != 0x80010106 {
			defer procCoUninitialize.Call()
		}

		a.runFadeSteps(proc, targetVol, duration, curSeq)
	}()
}

func (a *App) runFadeSteps(proc string, targetVol float64, duration time.Duration, curSeq uint64) {
	sessions := a.collectProcessAudioSessions(proc)
	defer releaseFadeSessions(sessions)

	if len(sessions) == 0 {
		a.setProcessVolumeIfSeq(proc, targetVol, curSeq)
		return
	}

	startVol := a.computeMaxSessionFactor(proc, sessions)
	if math.Abs(startVol-targetVol) < 0.001 {
		a.applyFadeSessionsIfSeq(proc, targetVol, curSeq, sessions)
		return
	}

	const steps = 25
	stepDur := duration / time.Duration(steps)
	for i := 1; i <= steps; i++ {
		time.Sleep(stepDur)
		t := float64(i) / float64(steps)
		vol := clampFloat64(startVol+(targetVol-startVol)*smoothStep(t), 0.0, 1.0)
		if !a.applyFadeSessionsIfSeq(proc, vol, curSeq, sessions) {
			return
		}
	}

	a.setProcessVolumeIfSeq(proc, targetVol, curSeq)
}
