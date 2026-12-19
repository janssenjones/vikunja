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
	"strings"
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
	// Undated tasks go out without dates, repeats and alarms (service.caldavundatedfiltercopies).
	Undated bool
}

// ViewFor is how cal looks to the user behind a.
func ViewFor(cal Calendar, a web.Auth) View {
	return View{
		TimeZone: TimeZoneOf(a),
		Undated:  servesUndatedCopies(cal),
	}
}

// servesUndatedCopies is true for a saved filter or Favorites when the setting is on. Their
// tasks also live in their real project's calendar, and clients that merge all calendars into
// one view (iOS Reminders' Today and Scheduled) would show each task once per calendar and fire
// every copy's alarms. Only the real project's copy carries dates and alarms then.
func servesUndatedCopies(cal Calendar) bool {
	_, isProject := cal.(*projectCalendar)
	return !isProject && config.ServiceCaldavUndatedFilterCopies.GetBool()
}

// shown is the task as the View renders it.
func (v View) shown(t *models.Task) *models.Task {
	if !v.Undated {
		return t
	}
	c := *t
	c.DueDate = time.Time{}
	c.StartDate = time.Time{}
	c.EndDate = time.Time{}
	c.RepeatAfter = 0
	c.RepeatMode = models.TaskRepeatModeDefault
	c.Reminders = nil
	return &c
}

// Dates are the task's dates as the View renders them, for the time-range filter.
func (v View) Dates(t *models.Task) TodoDates {
	return TaskDates(v.shown(t))
}

// undatedETagSuffix moves the ctag of an undated calendar when the setting is switched,
// so clients download its tasks again. Only saved filters and Favorites are undated, and
// they track no deletions, so their sync tokens are refused whether this parses or not.
const undatedETagSuffix = "-undated"

// servedCalendarETag is CalendarETag as cal is served.
func servedCalendarETag(cal Calendar, tasksUpdated time.Time) string {
	etag := CalendarETag(cal.Project(), tasksUpdated)
	if !servesUndatedCopies(cal) {
		return etag
	}
	return strings.TrimSuffix(etag, `"`) + undatedETagSuffix + `"`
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
		withComments = append(withComments, &models.TaskWithComments{Task: *v.shown(t)})
	}
	return GetCaldavTodosForTasks(&models.ProjectWithTasksAndBuckets{Project: *p}, withComments, v.TimeZone)
}
