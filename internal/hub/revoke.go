package hub

import "database/sql"

func (d *device) revoke(tx *sql.Tx) error {
	var err error
	d.Status = "revoked"
	d.Admin = false
	d.TokenManager = false
	d.Overrides = nil
	d.Projects = map[string]string{}
	d.Subscription = nil
	d.Credential = nil
	d.UnlockHash = ""
	d.Profile = Profile{}
	if _, err = tx.Exec("UPDATE devices SET token=NULL WHERE id=?", d.ID); err != nil {
		return err
	}
	d.Name = "revoked-" + d.ID
	return nil
}

func revokeMaster(tx *sql.Tx) error {
	if err := removeMaster(tx); err != nil {
		return err
	}
	if _, err := tx.Exec("DELETE FROM invites"); err != nil {
		return err
	}
	return expireMasterBrowsers(tx, true)
}

func expireMasterBrowsers(tx *sql.Tx, revoke bool) error {
	devices, err := list(tx)
	if err != nil {
		return err
	}
	for _, d := range devices {
		if d.Status == "revoked" || !d.Master && !d.MasterSession {
			continue
		}
		d.UnlockHash = ""
		d.MasterSession = false
		if revoke && d.Master {
			if err = d.revoke(tx); err != nil {
				return err
			}
			if _, err = tx.Exec("DELETE FROM events WHERE sender=? OR recipient=?", d.ID, d.ID); err != nil {
				return err
			}
		}
		if err = d.save(tx); err != nil {
			return err
		}
	}
	return nil
}
