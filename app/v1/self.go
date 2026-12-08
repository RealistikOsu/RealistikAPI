package v1

import (
	"strings"

	"github.com/RealistikOsu/RealistikAPI/common"
	"zxq.co/ripple/semantic-icons-ugc"
)

type donorInfoResponse struct {
	common.ResponseBase
	HasDonor   bool                 `json:"has_donor"`
	Expiration common.UnixTimestamp `json:"expiration"`
}

// UsersSelfDonorInfoGET returns information about the users' donor status
func UsersSelfDonorInfoGET(md common.MethodData) common.CodeMessager {
	var r donorInfoResponse
	var privileges uint64
	err := md.DB.QueryRow("SELECT privileges, donor_expire FROM users WHERE id = ?", md.ID()).
		Scan(&privileges, &r.Expiration)
	if err != nil {
		md.Err(err)
		return Err500
	}
	r.HasDonor = common.UserPrivileges(privileges)&common.UserPrivilegeDonor > 0
	r.Code = 200
	return r
}

type favouriteModeResponse struct {
	common.ResponseBase
	FavouriteMode int `json:"favourite_mode"`
}

// UsersSelfFavouriteModeGET gets the current user's favourite mode
func UsersSelfFavouriteModeGET(md common.MethodData) common.CodeMessager {
	var f favouriteModeResponse
	f.Code = 200
	if md.ID() == 0 {
		return f
	}
	err := md.DB.QueryRow("SELECT favourite_mode FROM user_profiles WHERE user_id = ?", md.ID()).
		Scan(&f.FavouriteMode)
	if err != nil {
		md.Err(err)
		return Err500
	}
	return f
}

type userSettingsData struct {
	UsernameAKA   *string `json:"username_aka"`
	FavouriteMode *int    `json:"favourite_mode"`
	CustomBadge   struct {
		singleBadge
		Show *bool `json:"show"`
	} `json:"custom_badge"`
	PlayStyle *int `json:"play_style"`
	DisableComments *bool `json:"disabled_comments"`
}

// UsersSelfSettingsPOST allows to modify information about the current user.
func UsersSelfSettingsPOST(md common.MethodData) common.CodeMessager {
	var d userSettingsData
	if err := md.Unmarshal(&d); err != nil {
		return ErrBadJSON
	}

	var canCustomBadge bool
	md.DB.QueryRow("SELECT can_custom_badge FROM user_profiles WHERE user_id = ?", md.ID()).Scan(&canCustomBadge)

	// input sanitisation
	if d.UsernameAKA != nil {
		*d.UsernameAKA = common.SanitiseString(*d.UsernameAKA)
	}
	if canCustomBadge {
		d.CustomBadge.Name = common.SanitiseString(d.CustomBadge.Name)
		d.CustomBadge.Icon = sanitiseIconName(d.CustomBadge.Icon)
	} else {
		d.CustomBadge.singleBadge = singleBadge{}
		d.CustomBadge.Show = nil
	}
	d.FavouriteMode = intPtrIn(0, d.FavouriteMode, 3)

	q := new(common.UpdateQuery).
		Add("p.username_aka", d.UsernameAKA).
		Add("p.favourite_mode", d.FavouriteMode).
		Add("p.custom_badge_name", d.CustomBadge.Name).
		Add("p.custom_badge_icon", d.CustomBadge.Icon).
		Add("p.show_custom_badge", d.CustomBadge.Show).
		Add("p.play_style", d.PlayStyle).
		Add("u.disabled_comments", d.DisableComments)
	if q.Fields() == "" {
		return UsersSelfSettingsGET(md)
	}
	_, err := md.DB.Exec("UPDATE users u, user_profiles p SET "+q.Fields()+" WHERE p.user_id = u.id AND u.id = ?", append(q.Parameters, md.ID())...)
	if err != nil {
		md.Err(err)
		return Err500
	}
	return UsersSelfSettingsGET(md)
}

func sanitiseIconName(s string) string {
	classes := strings.Split(s, " ")
	n := make([]string, 0, len(classes))
	for _, c := range classes {
		if !in(c, n) && in(c, semanticiconsugc.SaneIcons) {
			n = append(n, c)
		}
	}
	return strings.Join(n, " ")
}

func in(a string, b []string) bool {
	for _, x := range b {
		if x == a {
			return true
		}
	}
	return false
}

type userSettingsResponse struct {
	common.ResponseBase
	ID             int    `json:"id"`
	Username       string `json:"username"`
	Email          string `json:"email"`
	Flags          uint   `json:"flags"`
	CanCustomBadge bool   `json:"can_custom_badge"`
	userSettingsData
}

// UsersSelfSettingsGET allows to get "sensitive" information about the current user.
func UsersSelfSettingsGET(md common.MethodData) common.CodeMessager {
	var r userSettingsResponse
	r.Code = 200
	err := md.DB.QueryRow(`
SELECT
	u.id, u.username,
	u.email, p.username_aka, p.favourite_mode,
	p.show_custom_badge, p.custom_badge_icon,
	p.custom_badge_name, p.can_custom_badge,
	p.play_style, u.flags, u.disabled_comments
FROM users u
LEFT JOIN user_profiles p ON u.id = p.user_id
WHERE u.id = ?`, md.ID()).Scan(
		&r.ID, &r.Username,
		&r.Email, &r.UsernameAKA, &r.FavouriteMode,
		&r.CustomBadge.Show, &r.CustomBadge.Icon,
		&r.CustomBadge.Name, &r.CanCustomBadge,
		&r.PlayStyle, &r.Flags, &r.DisableComments,
	)
	if err != nil {
		md.Err(err)
		return Err500
	}
	if !r.CanCustomBadge {
		r.CustomBadge = struct {
			singleBadge
			Show *bool `json:"show"`
		}{}
	}
	return r
}

func intPtrIn(x int, y *int, z int) *int {
	if y == nil {
		return nil
	}
	if *y > z {
		return nil
	}
	if *y < x {
		return nil
	}
	return y
}
