//go:build darwin && !ios

package secrets

import (
	"errors"
	"fmt"
	"runtime"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

const (
	errSecItemNotFound    = -25300
	errSecDuplicateItem   = -25299
	kCFStringEncodingUTF8 = 0x08000100
)

type darwinKeeper struct {
	service string
}

// SystemKeeper returns the macOS Login Keychain keeper using Security.framework
// and CoreFoundation.framework directly via purego (zero MyGo / AppKit).
func SystemKeeper(service string) Keeper {
	return darwinKeeper{service: service}
}

type keychainAPI struct {
	err error

	// CoreFoundation
	cfDictCreateMutable func(allocator uintptr, capacity int64, keyCB, valCB uintptr) uintptr
	cfDictSetValue      func(dict, key, val uintptr)
	cfStrCreate         func(allocator uintptr, cstr *byte, encoding uint32) uintptr
	cfDataCreate        func(allocator uintptr, bytes unsafe.Pointer, length int64) uintptr
	cfDataGetLength     func(data uintptr) int64
	cfDataGetBytePtr    func(data uintptr) uintptr
	cfRelease           func(cf uintptr)

	dictKeyCB uintptr
	dictValCB uintptr
	cfTrue    uintptr

	// Security
	secItemCopyMatching func(query uintptr, result *uintptr) int32
	secItemAdd          func(attrs uintptr, result *uintptr) int32
	secItemUpdate       func(query, update uintptr) int32
	secItemDelete       func(query uintptr) int32

	kSecClass                uintptr
	kSecClassGenericPassword uintptr
	kSecAttrService          uintptr
	kSecAttrAccount          uintptr
	kSecAttrLabel            uintptr
	kSecValueData            uintptr
	kSecReturnData           uintptr
	kSecMatchLimit           uintptr
	kSecMatchLimitOne        uintptr
}

func cfConst(lib uintptr, name string) (uintptr, error) {
	p, err := purego.Dlsym(lib, name)
	if err != nil || p == 0 {
		return 0, fmt.Errorf("keychain: symbol %s: %w", name, err)
	}
	return **(**uintptr)(unsafe.Pointer(&p)), nil
}

var darwinKC = sync.OnceValue(func() *keychainAPI {
	k := &keychainAPI{}
	cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_GLOBAL|purego.RTLD_NOW)
	if err != nil {
		k.err = fmt.Errorf("keychain: CoreFoundation: %w", err)
		return k
	}
	sec, err := purego.Dlopen("/System/Library/Frameworks/Security.framework/Security", purego.RTLD_GLOBAL|purego.RTLD_NOW)
	if err != nil {
		k.err = fmt.Errorf("keychain: Security: %w", err)
		return k
	}

	purego.RegisterLibFunc(&k.cfDictCreateMutable, cf, "CFDictionaryCreateMutable")
	purego.RegisterLibFunc(&k.cfDictSetValue, cf, "CFDictionarySetValue")
	purego.RegisterLibFunc(&k.cfStrCreate, cf, "CFStringCreateWithCString")
	purego.RegisterLibFunc(&k.cfDataCreate, cf, "CFDataCreate")
	purego.RegisterLibFunc(&k.cfDataGetLength, cf, "CFDataGetLength")
	purego.RegisterLibFunc(&k.cfDataGetBytePtr, cf, "CFDataGetBytePtr")
	purego.RegisterLibFunc(&k.cfRelease, cf, "CFRelease")

	purego.RegisterLibFunc(&k.secItemCopyMatching, sec, "SecItemCopyMatching")
	purego.RegisterLibFunc(&k.secItemAdd, sec, "SecItemAdd")
	purego.RegisterLibFunc(&k.secItemUpdate, sec, "SecItemUpdate")
	purego.RegisterLibFunc(&k.secItemDelete, sec, "SecItemDelete")

	if k.dictKeyCB, err = purego.Dlsym(cf, "kCFTypeDictionaryKeyCallBacks"); err != nil {
		k.err = err
		return k
	}
	if k.dictValCB, err = purego.Dlsym(cf, "kCFTypeDictionaryValueCallBacks"); err != nil {
		k.err = err
		return k
	}
	for _, c := range []struct {
		lib  uintptr
		name string
		dst  *uintptr
	}{
		{cf, "kCFBooleanTrue", &k.cfTrue},
		{sec, "kSecClass", &k.kSecClass},
		{sec, "kSecClassGenericPassword", &k.kSecClassGenericPassword},
		{sec, "kSecAttrService", &k.kSecAttrService},
		{sec, "kSecAttrAccount", &k.kSecAttrAccount},
		{sec, "kSecAttrLabel", &k.kSecAttrLabel},
		{sec, "kSecValueData", &k.kSecValueData},
		{sec, "kSecReturnData", &k.kSecReturnData},
		{sec, "kSecMatchLimit", &k.kSecMatchLimit},
		{sec, "kSecMatchLimitOne", &k.kSecMatchLimitOne},
	} {
		v, err := cfConst(c.lib, c.name)
		if err != nil {
			k.err = err
			return k
		}
		*c.dst = v
	}
	return k
})

func (k *keychainAPI) newCFString(s string) uintptr {
	b := append([]byte(s), 0)
	ref := k.cfStrCreate(0, &b[0], kCFStringEncodingUTF8)
	runtime.KeepAlive(b)
	return ref
}

func (k *keychainAPI) newCFData(b []byte) uintptr {
	if len(b) == 0 {
		var zero byte
		return k.cfDataCreate(0, unsafe.Pointer(&zero), 0)
	}
	ref := k.cfDataCreate(0, unsafe.Pointer(&b[0]), int64(len(b)))
	runtime.KeepAlive(b)
	return ref
}

func (k *keychainAPI) newQuery(service, account string) (dict uintptr, release func()) {
	dict = k.cfDictCreateMutable(0, 0, k.dictKeyCB, k.dictValCB)
	svc := k.newCFString(service)
	acc := k.newCFString(account)
	k.cfDictSetValue(dict, k.kSecClass, k.kSecClassGenericPassword)
	k.cfDictSetValue(dict, k.kSecAttrService, svc)
	k.cfDictSetValue(dict, k.kSecAttrAccount, acc)
	k.cfRelease(svc)
	k.cfRelease(acc)
	return dict, func() { k.cfRelease(dict) }
}

func (k darwinKeeper) Get(key string) ([]byte, error) {
	api := darwinKC()
	if api.err != nil {
		return nil, api.err
	}
	q, free := api.newQuery(k.service, key)
	defer free()
	api.cfDictSetValue(q, api.kSecReturnData, api.cfTrue)
	api.cfDictSetValue(q, api.kSecMatchLimit, api.kSecMatchLimitOne)

	var result uintptr
	status := api.secItemCopyMatching(q, &result)
	if status == errSecItemNotFound {
		return nil, ErrNotFound
	}
	if status != 0 {
		return nil, fmt.Errorf("keychain: read: OSStatus %d", status)
	}
	if result == 0 {
		return nil, errors.New("keychain: read: no data")
	}
	defer api.cfRelease(result)
	n := api.cfDataGetLength(result)
	if n <= 0 {
		return []byte{}, nil
	}
	p := api.cfDataGetBytePtr(result)
	base := *(*unsafe.Pointer)(unsafe.Pointer(&p))
	return append([]byte(nil), unsafe.Slice((*byte)(base), n)...), nil
}

func (k darwinKeeper) Set(key string, value []byte) error {
	api := darwinKC()
	if api.err != nil {
		return api.err
	}
	data := api.newCFData(value)
	defer api.cfRelease(data)

	update := api.cfDictCreateMutable(0, 0, api.dictKeyCB, api.dictValCB)
	defer api.cfRelease(update)
	api.cfDictSetValue(update, api.kSecValueData, data)

	q, freeQ := api.newQuery(k.service, key)
	defer freeQ()
	if status := api.secItemUpdate(q, update); status != errSecItemNotFound {
		if status == 0 {
			return nil
		}
		return fmt.Errorf("keychain: update: OSStatus %d", status)
	}

	add, freeAdd := api.newQuery(k.service, key)
	defer freeAdd()
	lbl := api.newCFString(k.service)
	api.cfDictSetValue(add, api.kSecValueData, data)
	api.cfDictSetValue(add, api.kSecAttrLabel, lbl)
	api.cfRelease(lbl)

	status := api.secItemAdd(add, nil)
	if status == errSecDuplicateItem {
		status = api.secItemUpdate(q, update)
	}
	if status != 0 {
		return fmt.Errorf("keychain: write: OSStatus %d", status)
	}
	return nil
}

func (k darwinKeeper) Delete(key string) error {
	api := darwinKC()
	if api.err != nil {
		return api.err
	}
	q, free := api.newQuery(k.service, key)
	defer free()
	status := api.secItemDelete(q)
	if status == 0 || status == errSecItemNotFound {
		return nil
	}
	return fmt.Errorf("keychain: delete: OSStatus %d", status)
}
