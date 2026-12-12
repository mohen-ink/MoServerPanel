//go:build windows

package rdp

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/mohen-ink/MoServerPanel/internal/sysinfo"
)

const (
	nerrSuccess            = 0
	errorMoreData          = 234
	maxPreferredLength     = 0xFFFFFFFF
	filterNormalAccount    = 0x0002
	lockoutDurationForever = 0xFFFFFFFF

	ufAccountDisable = 0x0002
	ufLockout        = 0x0010

	userPrivGuest = 0
	userPrivUser  = 1
	userPrivAdmin = 2
)

var (
	modNetapi32          = windows.NewLazySystemDLL("netapi32.dll")
	procNetUserEnum      = modNetapi32.NewProc("NetUserEnum")
	procNetUserGetInfo   = modNetapi32.NewProc("NetUserGetInfo")
	procNetUserSetInfo   = modNetapi32.NewProc("NetUserSetInfo")
	procNetUserModalsGet = modNetapi32.NewProc("NetUserModalsGet")
	procNetUserModalsSet = modNetapi32.NewProc("NetUserModalsSet")
	procNetApiBufferFree = modNetapi32.NewProc("NetApiBufferFree")
)

type winUserModalsInfo3 struct {
	LockoutDuration          uint32 // seconds (0xFFFFFFFF = until admin unlocks)
	LockoutObservationWindow uint32 // seconds
	LockoutThreshold         uint32 // 0 = disabled
}

type winUserInfo1 struct {
	Name        *uint16
	Password    *uint16
	PasswordAge uint32
	Priv        uint32
	HomeDir     *uint16
	Comment     *uint16
	Flags       uint32
	ScriptPath  *uint16
}

type winUserInfo2 struct {
	Name         *uint16
	Password     *uint16
	PasswordAge  uint32
	Priv         uint32
	HomeDir      *uint16
	Comment      *uint16
	Flags        uint32
	ScriptPath   *uint16
	AuthFlags    uint32
	FullName     *uint16
	UsrComment   *uint16
	Parms        *uint16
	Workstations *uint16
	LastLogon    uint32
	LastLogoff   uint32
	AcctExpires  uint32
	MaxStorage   uint32
	UnitsPerWeek uint32
	LogonHours   *byte
	BadPwCount   uint32
	NumLogons    uint32
	LogonServer  *uint16
	CountryCode  uint32
	CodePage     uint32
}

type winUserInfo1008 struct {
	Flags uint32
}

type LockoutPolicy struct {
	Enabled                  bool `json:"enabled"`                  // true when threshold > 0
	Threshold                int  `json:"threshold"`                // 0 = disabled, 1..999 = bad attempts before lockout
	DurationMinutes          int  `json:"durationMinutes"`          // 0 = until administrator manually unlocks
	ObservationWindowMinutes int  `json:"observationWindowMinutes"` // window in minutes to reset bad count
}

type LocalUserInfo struct {
	Username   string     `json:"username"`
	FullName   string     `json:"fullName,omitempty"`
	Comment    string     `json:"comment,omitempty"`
	IsAdmin    bool       `json:"isAdmin"`
	Enabled    bool       `json:"enabled"`
	Locked     bool       `json:"locked"`
	BadPwCount uint32     `json:"badPwCount"`
	LastLogon  *time.Time `json:"lastLogon,omitempty"`
}

type AccountsOverview struct {
	Policy      LockoutPolicy   `json:"policy"`
	Users       []LocalUserInfo `json:"users"`
	LockedCount int             `json:"lockedCount"`
	IsAdmin     bool            `json:"isAdmin"`
}

// GetLockoutPolicy queries the local Windows Account Lockout Policy via NetUserModalsGet (level 3).
func GetLockoutPolicy() (LockoutPolicy, error) {
	var bufPtr *winUserModalsInfo3
	r1, _, _ := procNetUserModalsGet.Call(
		0, // local computer
		3, // USER_MODALS_INFO_3
		uintptr(unsafe.Pointer(&bufPtr)),
	)
	if r1 != nerrSuccess || bufPtr == nil {
		return LockoutPolicy{}, fmt.Errorf("读取 Windows 账户锁定策略失败 (code=%d)", r1)
	}
	defer procNetApiBufferFree.Call(uintptr(unsafe.Pointer(bufPtr)))

	durMin := 0
	if bufPtr.LockoutDuration != lockoutDurationForever {
		durMin = int(bufPtr.LockoutDuration / 60)
	}
	obsMin := int(bufPtr.LockoutObservationWindow / 60)

	return LockoutPolicy{
		Enabled:                  bufPtr.LockoutThreshold > 0,
		Threshold:                int(bufPtr.LockoutThreshold),
		DurationMinutes:          durMin,
		ObservationWindowMinutes: obsMin,
	}, nil
}

// UpdateLockoutPolicy updates the local Windows Account Lockout Policy via NetUserModalsSet (level 3).
// When Enabled is false or Threshold is 0, Windows account lockout is turned off completely
// (equivalent to `net accounts /lockoutthreshold:0`).
func (m *Manager) UpdateLockoutPolicy(in LockoutPolicy) (LockoutPolicy, error) {
	if !sysinfo.IsElevated() {
		return LockoutPolicy{}, errors.New("修改 Windows 账户锁定策略需要管理员权限")
	}

	cur, err := GetLockoutPolicy()
	if err != nil {
		// Fallback sensible defaults if unable to pre-read
		cur = LockoutPolicy{DurationMinutes: 30, ObservationWindowMinutes: 30}
	}

	threshold := in.Threshold
	if !in.Enabled {
		threshold = 0
	}
	if threshold < 0 || threshold > 999 {
		return LockoutPolicy{}, errors.New("账户锁定阈值必须在 0-999 之间（0 表示关闭锁定）")
	}
	if in.Enabled && threshold == 0 {
		return LockoutPolicy{}, errors.New("启用账户锁定时，锁定阈值必须至少为 1 次")
	}

	durMin := in.DurationMinutes
	obsMin := in.ObservationWindowMinutes

	if threshold == 0 {
		// Preserve valid non-zero duration/window values when disabling lockout
		if durMin <= 0 {
			durMin = cur.DurationMinutes
		}
		if durMin <= 0 {
			durMin = 30
		}
		if obsMin <= 0 {
			obsMin = cur.ObservationWindowMinutes
		}
		if obsMin <= 0 || obsMin > durMin {
			obsMin = durMin
		}
	} else {
		if durMin < 0 || durMin > 99999 {
			return LockoutPolicy{}, errors.New("锁定时长必须在 0-99999 分钟之间（0 表示直到管理员手动解锁）")
		}
		if obsMin < 1 || obsMin > 99999 {
			return LockoutPolicy{}, errors.New("观察复位窗口必须在 1-99999 分钟之间")
		}
		if durMin > 0 && obsMin > durMin {
			return LockoutPolicy{}, errors.New("观察复位窗口不能大于锁定时长")
		}
	}

	var durSec uint32
	if durMin == 0 && threshold > 0 {
		durSec = lockoutDurationForever
	} else {
		durSec = uint32(durMin * 60)
	}

	info := winUserModalsInfo3{
		LockoutDuration:          durSec,
		LockoutObservationWindow: uint32(obsMin * 60),
		LockoutThreshold:         uint32(threshold),
	}

	var parmErr uint32
	r1, _, _ := procNetUserModalsSet.Call(
		0, // local computer
		3, // USER_MODALS_INFO_3
		uintptr(unsafe.Pointer(&info)),
		uintptr(unsafe.Pointer(&parmErr)),
	)
	if r1 != nerrSuccess {
		return LockoutPolicy{}, fmt.Errorf("更新 Windows 账户锁定策略失败 (code=%d, parm=%d)", r1, parmErr)
	}

	return GetLockoutPolicy()
}

// ListLocalUsers enumerates normal local Windows user accounts via NetUserEnum (level 2),
// exposing lock status (UF_LOCKOUT), consecutive bad password count, and admin privilege.
func ListLocalUsers() ([]LocalUserInfo, error) {
	var all []LocalUserInfo
	var resumeHandle uint32

	for {
		var bufPtr *winUserInfo2
		var entriesRead uint32
		var totalEntries uint32

		r1, _, _ := procNetUserEnum.Call(
			0, // local computer
			2, // USER_INFO_2
			filterNormalAccount,
			uintptr(unsafe.Pointer(&bufPtr)),
			maxPreferredLength,
			uintptr(unsafe.Pointer(&entriesRead)),
			uintptr(unsafe.Pointer(&totalEntries)),
			uintptr(unsafe.Pointer(&resumeHandle)),
		)
		if r1 != nerrSuccess && r1 != errorMoreData {
			return nil, fmt.Errorf("枚举本地 Windows 账户失败 (code=%d)", r1)
		}

		if bufPtr != nil && entriesRead > 0 {
			slice := unsafe.Slice(bufPtr, int(entriesRead))
			for _, u := range slice {
				name := ""
				if u.Name != nil {
					name = windows.UTF16PtrToString(u.Name)
				}
				if name == "" {
					continue
				}
				fullName := ""
				if u.FullName != nil {
					fullName = strings.TrimSpace(windows.UTF16PtrToString(u.FullName))
				}
				comment := ""
				if u.Comment != nil {
					comment = strings.TrimSpace(windows.UTF16PtrToString(u.Comment))
				}
				var lastLogon *time.Time
				if u.LastLogon > 0 {
					t := time.Unix(int64(u.LastLogon), 0)
					lastLogon = &t
				}

				all = append(all, LocalUserInfo{
					Username:   name,
					FullName:   fullName,
					Comment:    comment,
					IsAdmin:    u.Priv == userPrivAdmin,
					Enabled:    u.Flags&ufAccountDisable == 0,
					Locked:     u.Flags&ufLockout != 0,
					BadPwCount: u.BadPwCount,
					LastLogon:  lastLogon,
				})
			}
			procNetApiBufferFree.Call(uintptr(unsafe.Pointer(bufPtr)))
		} else if bufPtr != nil {
			procNetApiBufferFree.Call(uintptr(unsafe.Pointer(bufPtr)))
		}

		if r1 != errorMoreData {
			break
		}
	}

	// Sort: locked first -> enabled admins -> enabled users -> disabled accounts
	sort.Slice(all, func(i, j int) bool {
		if all[i].Locked != all[j].Locked {
			return all[i].Locked
		}
		if all[i].Enabled != all[j].Enabled {
			return all[i].Enabled
		}
		if all[i].IsAdmin != all[j].IsAdmin {
			return all[i].IsAdmin
		}
		return strings.ToLower(all[i].Username) < strings.ToLower(all[j].Username)
	})

	return all, nil
}

// UnlockLocalUser immediately clears the UF_LOCKOUT flag on a local Windows user via NetUserSetInfo (level 1008).
func (m *Manager) UnlockLocalUser(username string) error {
	if !sysinfo.IsElevated() {
		return errors.New("解锁本地 Windows 账户需要管理员权限")
	}
	user := strings.TrimSpace(username)
	if user == "" {
		return errors.New("用户名不能为空")
	}

	userPtr, err := windows.UTF16PtrFromString(user)
	if err != nil {
		return fmt.Errorf("无效的用户名: %w", err)
	}

	var bufPtr *winUserInfo1
	r1, _, _ := procNetUserGetInfo.Call(
		0,
		uintptr(unsafe.Pointer(userPtr)),
		1, // USER_INFO_1
		uintptr(unsafe.Pointer(&bufPtr)),
	)
	if r1 != nerrSuccess || bufPtr == nil {
		return fmt.Errorf("查询本地账户 %q 失败 (code=%d)", user, r1)
	}
	flags := bufPtr.Flags
	procNetApiBufferFree.Call(uintptr(unsafe.Pointer(bufPtr)))

	// Clear UF_LOCKOUT bit while preserving all other account flags
	flags &^= ufLockout
	info := winUserInfo1008{Flags: flags}
	var parmErr uint32
	r2, _, _ := procNetUserSetInfo.Call(
		0,
		uintptr(unsafe.Pointer(userPtr)),
		1008, // USER_INFO_1008 (usri1008_flags)
		uintptr(unsafe.Pointer(&info)),
		uintptr(unsafe.Pointer(&parmErr)),
	)
	if r2 != nerrSuccess {
		return fmt.Errorf("解锁本地账户 %q 失败 (code=%d, parm=%d)", user, r2, parmErr)
	}
	return nil
}

// AccountsOverview returns the current lockout policy, local accounts, and locked count.
func (m *Manager) AccountsOverview() (AccountsOverview, error) {
	policy, polErr := GetLockoutPolicy()
	users, usrErr := ListLocalUsers()
	if polErr != nil && usrErr != nil {
		return AccountsOverview{}, polErr
	}
	if users == nil {
		users = []LocalUserInfo{}
	}
	locked := 0
	for _, u := range users {
		if u.Locked {
			locked++
		}
	}
	return AccountsOverview{
		Policy:      policy,
		Users:       users,
		LockedCount: locked,
		IsAdmin:     sysinfo.IsElevated(),
	}, nil
}
