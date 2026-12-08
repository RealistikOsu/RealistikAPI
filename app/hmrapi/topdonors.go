package hmrapi

import (
	"github.com/RealistikOsu/RealistikAPI/common"
)

type userData struct {
	ID             int                  `json:"id"`
	Username       string               `json:"username"`
	UsernameAKA    string               `json:"username_aka"`
	RegisteredOn   common.UnixTimestamp `json:"registered_on"`
	LatestActivity common.UnixTimestamp `json:"latest_activity"`
	Country        string               `json:"country"`
	Expiration     common.UnixTimestamp `json:"expiration"`
}

type topDonorsResponse struct {
	common.ResponseBase
	Users []userData `json:"users"`
}

const lbUserQuery = `
SELECT
	users.id, users.username, user_profiles.username_aka, users.register_datetime, users.latest_activity,
	users.country, users.donor_expire
FROM users
INNER JOIN user_profiles ON user_profiles.user_id = users.id
WHERE users.privileges & 4 > 0 AND users.privileges & 8 = 0
ORDER BY users.donor_expire DESC
LIMIT 8
`

func TopDonorsGET(md common.MethodData) common.CodeMessager {
	var resp topDonorsResponse
	resp.Code = 200

	rows, err := md.DB.Query(lbUserQuery)
	if err != nil {
		md.Err(err)
		return common.SimpleResponse(500, "Oh god Realistik broke something again didnt he")
	}
	defer rows.Close()
	for rows.Next() {
		var u userData
		err := rows.Scan(
			&u.ID, &u.Username, &u.UsernameAKA, &u.RegisteredOn, &u.LatestActivity,
			&u.Country, &u.Expiration,
		)
		if err != nil {
			md.Err(err)
			continue
		}
		resp.Users = append(resp.Users, u)
	}

	return resp
}

//Thank you Kurikku!!
//https://github.com/osukurikku/api/blob/master/vendor/github.com/KotRikD/krapi/topdonors.go
