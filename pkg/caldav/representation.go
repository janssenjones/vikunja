// Vikunja is a to-do list application to facilitate your life.
// Copyright 2018-present Vikunja and contributors. All rights reserved.
//
// This program is free software: you can redistribute it and/or modify
// it under the terms of the GNU Affero General Public License as published by
// the Free Software Foundation, either version 3 of the License, or
// (at your option) any later version.
//
// This program is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
// GNU Affero General Public License for more details.
//
// You should have received a copy of the GNU Affero General Public License
// along with this program.  If not, see <https://www.gnu.org/licenses/>.

package caldav

import (
	"strconv"
	"time"

	"code.vikunja.io/api/pkg/config"
	"code.vikunja.io/api/pkg/log"
	"code.vikunja.io/api/pkg/models"
	"code.vikunja.io/api/pkg/user"
	"code.vikunja.io/api/pkg/utils"
	"code.vikunja.io/api/pkg/web"
)

// View is how a calendar's tasks look to the user reading them. Every render of a task
// for that user, and every ETag a write is checked against, must use the same View.
type View struct {
	// TimeZone is the zone DTSTART and DUE are written in and floating times are read in.
	TimeZone *time.Location
}

// ViewFor is the View of the user behind a.
func ViewFor(a web.Auth) View {
	return View{TimeZone: TimeZoneOf(a)}
}

// TimeZoneOf is the user's time zone setting, else the service time zone, as for reminder notifications.
func TimeZoneOf(a web.Auth) *time.Location {
	if u, isUser := a.(*user.User); isUser && u.Timezone != "" {
		loc, err := time.LoadLocation(u.Timezone)
		if err == nil {
			return loc
		}
		log.Warningf("[CALDAV] Invalid time zone %q for user %d, using the service time zone: %v", u.Timezone, u.ID, err)
	}
	return config.GetTimeZone()
}

// updated has only second precision, so it cannot tell two writes in one second apart (#4536).
// The hash is over the rendering, so a change of time zone moves it too.
func TaskETag(t *models.Task, v View) string {
	return `"` + utils.ETag([]byte(RenderTask(t, v))) + `"`
}

// The ctag and sync-token derive from this, so a purge must move it too.
func CalendarETag(p *models.Project, tasksUpdated time.Time) string {
	latest := p.Updated
	if tasksUpdated.After(latest) {
		latest = tasksUpdated
	}

	etag := strconv.FormatInt(p.ID, 10) + "-" + strconv.FormatInt(latest.Unix(), 10)
	if !p.LastPurgedAt.IsZero() {
		etag += ";purge=" + strconv.FormatInt(p.LastPurgedAt.Unix(), 10)
	}
	return `"` + etag + `"`
}

func RenderTask(t *models.Task, v View) string {
	return RenderCalendar(&models.Project{}, []*models.Task{t}, v)
}

func RenderCalendar(p *models.Project, tasks []*models.Task, v View) string {
	withComments := make([]*models.TaskWithComments, 0, len(tasks))
	for _, t := range tasks {
		withComments = append(withComments, &models.TaskWithComments{Task: *t})
	}
	return GetCaldavTodosForTasks(&models.ProjectWithTasksAndBuckets{Project: *p}, withComments, v.TimeZone)
}
