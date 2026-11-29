package domain

import (
	"fmt"
	"io"
	"strconv"
)

type UserID string

// UnmarshalGQL converts a GraphQL value to a UserID.
func (u *UserID) UnmarshalGQL(v any) error {
	str, ok := v.(string)
	if !ok {
		return fmt.Errorf("%v must be a string", v)
	}
	*u = UserID(str)
	return nil
}

// MarshalGQL converts a UserID to a GraphQL value.
func (u UserID) MarshalGQL(w io.Writer) {
	fmt.Fprint(w, strconv.Quote(string(u)))
}

type User struct {
	ID              UserID
	Name            string
	Email           Email
	Settings        *UserSettings
	Profile         Profile
	OptionalProfile Profile
	Address         Address
	OptionalAddress Address
	ProfilePic      string
}
