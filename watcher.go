package main

import (
	"fmt"
	"os"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

type audioPolicySnapshot struct {
	enabled      bool
	currentFg    string
	currentFgPid uint32
	managed      map[string]bool
}

func (a *App) syncPolicySnapshot() {
	managedCopy := make(map[string]bool, len(a.managed))
	for k, v := range a.managed {
		if v {
			managedCopy[k] = true
		}
	}
	a.policyMu.Lock()
	a.policy = audioPolicySnapshot{
		enabled:      a.config.Enabled,
		currentFg:    a.currentFg,
		currentFgPid: a.currentFgPid,
		managed:      managedCopy,
	}
	a.policyMu.Unlock()
}

func (a *App) getPolicySnapshot() audioPolicySnapshot {
	a.policyMu.RLock()
	pol := a.policy
	a.policyMu.RUnlock()
	return pol
}

func findBackgroundManagedTargetForPid(pid uint32, snap *processSnapshot, pol audioPolicySnapshot) (string, bool) {
	if !pol.enabled || len(pol.managed) == 0 || pid == 0 || pid == 4 {
		return "", false
	}
	var matched []string
	for targetProc := range pol.managed {
		if snap.isDescendantOf(pid, targetProc) {
			if strings.EqualFold(targetProc, pol.currentFg) || (pol.currentFgPid != 0 && snap.isDescendantOf(pol.currentFgPid, targetProc)) {
				return "", false
			}
			matched = append(matched, targetProc)
		}
	}
	if len(matched) == 0 {
		return "", false
	}
	sort.Strings(matched)
	return matched[0], true
}

func (a *App) enforceBackgroundMuteAllSessions() {
	pol := a.getPolicySnapshot()
	if !pol.enabled || len(pol.managed) == 0 {
		return
	}
	snap := buildProcessSnapshot()

	a.audioOpMu.Lock()
	defer a.audioOpMu.Unlock()

	pol = a.getPolicySnapshot()
	if !pol.enabled || len(pol.managed) == 0 {
		return
	}

	iterateAllAudioSessions(&snap, func(sessionKey string, pid uint32, s *processSnapshot, pChanVol uintptr, pSimpleVol uintptr) {
		if targetProc, shouldMute := findBackgroundManagedTargetForPid(pid, s, pol); shouldMute {
			a.applyVolumeToSession(sessionKey, targetProc, pChanVol, pSimpleVol, 0.0)
		}
	})
}

func (a *App) handleNewAudioSession(pSessCtrl uintptr) {
	if pSessCtrl == 0 {
		return
	}
	defer callCOM(pSessCtrl, 2)

	pol := a.getPolicySnapshot()
	if !pol.enabled || len(pol.managed) == 0 {
		return
	}

	var pCtrl2 uintptr
	if hr, _, _ := callCOM(pSessCtrl, 0, uintptr(unsafe.Pointer(&IID_IAudioSessionControl2)), uintptr(unsafe.Pointer(&pCtrl2))); int32(hr) < 0 || pCtrl2 == 0 {
		return
	}
	defer callCOM(pCtrl2, 2)

	var pid uint32
	callCOM(pCtrl2, 14, uintptr(unsafe.Pointer(&pid)))
	if pid == 0 || pid == 4 || pid == uint32(os.Getpid()) {
		return
	}

	snap := buildProcessSnapshot()
	if _, shouldMute := findBackgroundManagedTargetForPid(pid, &snap, pol); !shouldMute {
		return
	}

	var pInstId *uint16
	var sessionKey string
	if hrInst, _, _ := callCOM(pCtrl2, 13, uintptr(unsafe.Pointer(&pInstId))); int32(hrInst) >= 0 && pInstId != nil {
		sessionKey = readUTF16Ptr(pInstId)
		procCoTaskMemFree.Call(uintptr(unsafe.Pointer(pInstId)))
	}
	if sessionKey == "" {
		sessionKey = fmt.Sprintf("pid:%d", pid)
	}

	var pChanVol uintptr
	if hrCV, _, _ := callCOM(pSessCtrl, 0, uintptr(unsafe.Pointer(&IID_IChannelAudioVolume)), uintptr(unsafe.Pointer(&pChanVol))); int32(hrCV) < 0 {
		pChanVol = 0
	} else if pChanVol != 0 {
		defer callCOM(pChanVol, 2)
	}

	var pSimpleVol uintptr
	if hrSV, _, _ := callCOM(pSessCtrl, 0, uintptr(unsafe.Pointer(&IID_ISimpleAudioVolume)), uintptr(unsafe.Pointer(&pSimpleVol))); int32(hrSV) < 0 {
		pSimpleVol = 0
	} else if pSimpleVol != 0 {
		defer callCOM(pSimpleVol, 2)
	}

	if pChanVol == 0 && pSimpleVol == 0 {
		return
	}

	a.audioOpMu.Lock()
	defer a.audioOpMu.Unlock()

	pol2 := a.getPolicySnapshot()
	if targetProc2, shouldMute2 := findBackgroundManagedTargetForPid(pid, &snap, pol2); shouldMute2 {
		a.applyVolumeToSession(sessionKey, targetProc2, pChanVol, pSimpleVol, 0.0)
	}
}

type comCallbackObj struct {
	vtblPtr  uintptr
	refCount int32
	iid      GUID
}

type audioSessionWatcher struct {
	app             *App
	sessionCh       chan uintptr
	deviceChangedCh chan struct{}
	stopCh          chan struct{}
	doneCh          chan struct{}
	stopOnce        sync.Once

	pinner          runtime.Pinner
	sessionNotifObj *comCallbackObj
	sessionVtbl     [4]uintptr
	mmClientObj     *comCallbackObj
	mmClientVtbl    [8]uintptr
	sessionNotifPtr uintptr
	mmClientPtr     uintptr
}

var (
	activeAudioWatcherMu sync.RWMutex
	activeAudioWatcher   *audioSessionWatcher
)

func getActiveAudioWatcher() *audioSessionWatcher {
	activeAudioWatcherMu.RLock()
	w := activeAudioWatcher
	activeAudioWatcherMu.RUnlock()
	return w
}

func resolveComCallbackObj(this uintptr) *comCallbackObj {
	w := getActiveAudioWatcher()
	if w == nil {
		return nil
	}
	if this == w.sessionNotifPtr {
		return w.sessionNotifObj
	}
	if this == w.mmClientPtr {
		return w.mmClientObj
	}
	return nil
}

var (
	comQueryInterfaceCb = syscall.NewCallback(func(this, riid, ppvObject uintptr) uintptr {
		const (
			sOK          = 0x00000000
			eNoInterface = 0x80004002
			ePointer     = 0x80004003
		)
		if ppvObject == 0 {
			return ePointer
		}
		ppv := (*uintptr)(*(*unsafe.Pointer)(unsafe.Pointer(&ppvObject)))
		*ppv = 0
		if riid == 0 {
			return ePointer
		}
		obj := resolveComCallbackObj(this)
		if obj == nil {
			return eNoInterface
		}
		reqIID := *(*GUID)(*(*unsafe.Pointer)(unsafe.Pointer(&riid)))
		if reqIID == IID_IUnknown || reqIID == obj.iid {
			*ppv = this
			atomic.AddInt32(&obj.refCount, 1)
			return sOK
		}
		return eNoInterface
	})

	comAddRefCb = syscall.NewCallback(func(this uintptr) uintptr {
		obj := resolveComCallbackObj(this)
		if obj == nil {
			return 1
		}
		return uintptr(atomic.AddInt32(&obj.refCount, 1))
	})

	comReleaseCb = syscall.NewCallback(func(this uintptr) uintptr {
		obj := resolveComCallbackObj(this)
		if obj == nil {
			return 0
		}
		return uintptr(atomic.AddInt32(&obj.refCount, -1))
	})

	sessionNotifOnCreatedCb = syscall.NewCallback(func(_ uintptr, pNewSession uintptr) uintptr {
		w := getActiveAudioWatcher()
		if w != nil && pNewSession != 0 {
			callCOM(pNewSession, 1)
			select {
			case w.sessionCh <- pNewSession:
			default:
				callCOM(pNewSession, 2)
			}
		}
		return 0
	})

	mmClientDeviceStateChangedCb = syscall.NewCallback(func(_ uintptr, _ uintptr, _ uintptr) uintptr {
		if w := getActiveAudioWatcher(); w != nil {
			w.signalDeviceChange()
		}
		return 0
	})

	mmClientDeviceAddedCb = syscall.NewCallback(func(_ uintptr, _ uintptr) uintptr {
		if w := getActiveAudioWatcher(); w != nil {
			w.signalDeviceChange()
		}
		return 0
	})

	mmClientDeviceRemovedCb = syscall.NewCallback(func(_ uintptr, _ uintptr) uintptr {
		if w := getActiveAudioWatcher(); w != nil {
			w.signalDeviceChange()
		}
		return 0
	})

	mmClientDefaultDeviceChangedCb = syscall.NewCallback(func(_ uintptr, _ uintptr, _ uintptr, _ uintptr) uintptr {
		if w := getActiveAudioWatcher(); w != nil {
			w.signalDeviceChange()
		}
		return 0
	})

	mmClientPropertyChangedCb = syscall.NewCallback(func(_ uintptr, _ uintptr, _ uintptr) uintptr {
		return 0
	})
)

func newAudioSessionWatcher(a *App) *audioSessionWatcher {
	w := &audioSessionWatcher{
		app:             a,
		sessionCh:       make(chan uintptr, 64),
		deviceChangedCh: make(chan struct{}, 1),
		stopCh:          make(chan struct{}),
		doneCh:          make(chan struct{}),
	}

	w.sessionVtbl = [4]uintptr{
		comQueryInterfaceCb,
		comAddRefCb,
		comReleaseCb,
		sessionNotifOnCreatedCb,
	}
	w.mmClientVtbl = [8]uintptr{
		comQueryInterfaceCb,
		comAddRefCb,
		comReleaseCb,
		mmClientDeviceStateChangedCb,
		mmClientDeviceAddedCb,
		mmClientDeviceRemovedCb,
		mmClientDefaultDeviceChangedCb,
		mmClientPropertyChangedCb,
	}

	w.pinner.Pin(&w.sessionVtbl[0])
	w.pinner.Pin(&w.mmClientVtbl[0])

	w.sessionNotifObj = &comCallbackObj{
		vtblPtr:  uintptr(unsafe.Pointer(&w.sessionVtbl[0])),
		refCount: 1,
		iid:      IID_IAudioSessionNotification,
	}
	w.mmClientObj = &comCallbackObj{
		vtblPtr:  uintptr(unsafe.Pointer(&w.mmClientVtbl[0])),
		refCount: 1,
		iid:      IID_IMMNotificationClient,
	}

	w.pinner.Pin(w.sessionNotifObj)
	w.pinner.Pin(w.mmClientObj)

	w.sessionNotifPtr = uintptr(unsafe.Pointer(w.sessionNotifObj))
	w.mmClientPtr = uintptr(unsafe.Pointer(w.mmClientObj))
	return w
}

func (w *audioSessionWatcher) signalDeviceChange() {
	select {
	case w.deviceChangedCh <- struct{}{}:
	default:
	}
}

func (w *audioSessionWatcher) stop() {
	if w == nil {
		return
	}
	w.stopOnce.Do(func() {
		close(w.stopCh)
	})
	select {
	case <-w.doneCh:
	case <-time.After(500 * time.Millisecond):
	}
}

func getDeviceID(pDev uintptr) string {
	if pDev == 0 {
		return ""
	}
	var pId *uint16
	if hr, _, _ := callCOM(pDev, 5, uintptr(unsafe.Pointer(&pId))); int32(hr) < 0 || pId == nil {
		return ""
	}
	id := readUTF16Ptr(pId)
	procCoTaskMemFree.Call(uintptr(unsafe.Pointer(pId)))
	return id
}

func (a *App) startAudioWatcher() {
	if a.audioWatcher != nil {
		return
	}
	a.syncPolicySnapshot()
	w := newAudioSessionWatcher(a)
	a.audioWatcher = w

	activeAudioWatcherMu.Lock()
	activeAudioWatcher = w
	activeAudioWatcherMu.Unlock()

	go w.run()
}

func (a *App) stopAudioWatcher() {
	if a.audioWatcher == nil {
		return
	}
	w := a.audioWatcher
	a.audioWatcher = nil
	w.stop()

	activeAudioWatcherMu.Lock()
	if activeAudioWatcher == w {
		activeAudioWatcher = nil
	}
	activeAudioWatcherMu.Unlock()
}

func (w *audioSessionWatcher) run() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer close(w.doneCh)
	defer w.pinner.Unpin()

	hrInit, _, _ := procCoInitialize.Call(0, 0) // COINIT_MULTITHREADED
	if int32(hrInit) >= 0 || hrInit == 0x80010106 {
		if hrInit != 0x80010106 {
			defer procCoUninitialize.Call()
		}
	} else {
		return
	}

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

	if hrReg, _, _ := callCOM(pEnum, 6, w.mmClientPtr); int32(hrReg) >= 0 {
		defer callCOM(pEnum, 7, w.mmClientPtr)
	}

	registeredMgrs := make(map[string]uintptr)
	defer func() {
		for _, pMgr := range registeredMgrs {
			callCOM(pMgr, 7, w.sessionNotifPtr)
			callCOM(pMgr, 2)
		}
		for {
			select {
			case pSess := <-w.sessionCh:
				if pSess != 0 {
					callCOM(pSess, 2)
				}
			default:
				return
			}
		}
	}()

	syncEndpoints := func() bool {
		devs := collectActiveRenderDevices(pEnum)
		activeSet := make(map[string]bool, len(devs))
		addedNew := false

		for idx, pDev := range devs {
			devID := getDeviceID(pDev)
			if devID == "" {
				devID = fmt.Sprintf("idx:%d:%x", idx, pDev)
			}
			activeSet[devID] = true

			if _, exists := registeredMgrs[devID]; !exists {
				var pMgr uintptr
				if hrMgr, _, _ := callCOM(pDev, 3, uintptr(unsafe.Pointer(&IID_IAudioSessionManager2)), 1, 0, uintptr(unsafe.Pointer(&pMgr))); int32(hrMgr) >= 0 && pMgr != 0 {
					if hrSess, _, _ := callCOM(pMgr, 6, w.sessionNotifPtr); int32(hrSess) >= 0 {
						// Required by WASAPI: calling GetCount arms OnSessionCreated notifications.
						var pSessEnum uintptr
						if hrEnum, _, _ := callCOM(pMgr, 5, uintptr(unsafe.Pointer(&pSessEnum))); int32(hrEnum) >= 0 && pSessEnum != 0 {
							var count int32
							callCOM(pSessEnum, 3, uintptr(unsafe.Pointer(&count)))
							callCOM(pSessEnum, 2)
						}
						registeredMgrs[devID] = pMgr
						addedNew = true
					} else {
						callCOM(pMgr, 2)
					}
				}
			}
			callCOM(pDev, 2)
		}

		for devID, pMgr := range registeredMgrs {
			if !activeSet[devID] {
				callCOM(pMgr, 7, w.sessionNotifPtr)
				callCOM(pMgr, 2)
				delete(registeredMgrs, devID)
			}
		}
		return addedNew
	}

	syncEndpoints()

	for {
		select {
		case <-w.stopCh:
			return
		case pSessCtrl := <-w.sessionCh:
			w.app.handleNewAudioSession(pSessCtrl)
		case <-w.deviceChangedCh:
			select {
			case <-w.stopCh:
				return
			case <-time.After(150 * time.Millisecond):
			}
		drainDeviceLoop:
			for {
				select {
				case <-w.deviceChangedCh:
				default:
					break drainDeviceLoop
				}
			}
			if syncEndpoints() {
				w.app.enforceBackgroundMuteAllSessions()
			}
		}
	}
}
