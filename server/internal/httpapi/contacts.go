package httpapi

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/unownone/jobos/server/internal/store"
)

func (s *Server) patchContact(c *gin.Context, p *store.Person, body map[string]any) error {
	if _, legacy := body["linkedin"]; legacy {
		if _, canonical := body["linkedin_url"]; canonical {
			return errString("use only one profile field")
		}
		body["linkedin_url"] = body["linkedin"]
	}
	for key, target := range map[string]*string{"name": &p.Name, "title": &p.Title, "company": &p.Company, "email": &p.Email, "notes": &p.Notes, "linkedin_url": &p.LinkedinURL} {
		if v, ok := body[key].(string); ok {
			*target = strings.TrimSpace(v)
		}
	}
	if p.Name == "" {
		return errString("name is required")
	}
	if b, ok := body["do_not_contact"].(bool); ok {
		p.DoNotContact = b
	}
	if err := editLinks(p, body); err != nil {
		return err
	}
	if !s.validLinks(c, p.AccountID, *p) {
		return errString("invalid or duplicate job link")
	}
	return nil
}

func editLinks(p *store.Person, body map[string]any) error {
	_, primary := body["job_id"]
	_, others := body["other_job_ids"]
	_, link := body["link_job_id"]
	_, unlink := body["unlink_job_id"]
	if link || unlink {
		if primary || others || link && unlink {
			return errString("use one link operation or supply job_id and other_job_ids")
		}
		key := "link_job_id"
		if unlink {
			key = "unlink_job_id"
		}
		id := strings.TrimSpace(strAny(body[key]))
		if id == "" {
			return errString("job ID is required")
		}
		if link {
			if id == p.JobID || slices.Contains(p.OtherJobIDs, id) {
				return nil
			}
			if p.JobID == "" {
				p.JobID = id
			} else {
				p.OtherJobIDs = append(slices.Clone(p.OtherJobIDs), id)
			}
		} else if p.JobID == id {
			p.JobID = ""
			if len(p.OtherJobIDs) > 0 {
				p.JobID, p.OtherJobIDs = p.OtherJobIDs[0], p.OtherJobIDs[1:]
			}
		} else if i := slices.Index(p.OtherJobIDs, id); i >= 0 {
			p.OtherJobIDs = slices.Delete(slices.Clone(p.OtherJobIDs), i, i+1)
		}
		return nil
	}
	if primary {
		id, ok := body["job_id"].(string)
		if !ok {
			return errString("job_id must be a string")
		}
		p.JobID = strings.TrimSpace(id)
	}
	if others {
		raw, err := json.Marshal(body["other_job_ids"])
		var ids []string
		if err != nil || json.Unmarshal(raw, &ids) != nil {
			return errString("invalid job links")
		}
		p.OtherJobIDs = ids
	}
	return nil
}
