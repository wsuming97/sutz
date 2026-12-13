package notifier

import (
	"fmt"
	"math"
	"time"

	"github.com/komari-monitor/komari/database/clients"
	"github.com/komari-monitor/komari/database/models"
	messageevent "github.com/komari-monitor/komari/database/models/messageEvent"
	"github.com/komari-monitor/komari/pkg/config"
	"github.com/komari-monitor/komari/utils/messageSender"
	"github.com/komari-monitor/komari/utils/renewal"
)

func CheckExpireScheduledWork() {
	CheckExpire()
}

func CheckExpire() {
	enabled, err := config.GetAs[bool](config.ExpireNotificationEnabledKey, false)
	if err != nil {
		return
	}
	notificationLeadDays, err := config.GetAs[int](config.ExpireNotificationLeadDaysKey, 7)
	if err != nil {
		notificationLeadDays = 7
	}

	clients_all, err := clients.GetAllClientBasicInfo()
	if err != nil {
		return
	}

	checkTime := time.Now()

	// 过期提醒检查（仅当启用过期通知时）
	if enabled {

		type clientToExpireInfo struct {
			Name     string
			DaysLeft int
		}

		var clientLeadToExpire []clientToExpireInfo

		for _, client := range clients_all {
			clientExpireTime := client.ExpiredAt.ToTime()

			if clientExpireTime.Before(checkTime) {
				continue
			}

			notificationThreshold := checkTime.Add(time.Duration(notificationLeadDays) * 24 * time.Hour)

			if clientExpireTime.Before(notificationThreshold) || clientExpireTime.Equal(notificationThreshold) {
				remainingDuration := clientExpireTime.Sub(checkTime)
				daysLeft := int(math.Ceil(remainingDuration.Hours() / 24))

				clientLeadToExpire = append(clientLeadToExpire, clientToExpireInfo{
					Name:     client.Name,
					DaysLeft: daysLeft,
				})
			}
		}

		if len(clientLeadToExpire) > 0 {
			message := ""
			for _, clientInfo := range clientLeadToExpire {
				message += fmt.Sprintf("• %s (%dd)\n", clientInfo.Name, clientInfo.DaysLeft)
			}
			messageSender.SendEvent(models.EventMessage{
				Event:   messageevent.Expire,
				Time:    time.Now(),
				Message: message,
				Emoji:   "⏳",
			})
		}
	}

	for _, client := range clients_all {
		renewal.CheckAndAutoRenewal(client)
	}
}
