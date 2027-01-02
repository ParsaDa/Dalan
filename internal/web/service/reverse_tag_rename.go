package service

import (
	"encoding/json"
	"fmt"
	"strings"

	"gorm.io/gorm"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

// followReverseTag points everything on this server that left through a reverse tunnel at its new tag. Left
// behind, the panel and its nodes would go straight out. It reports whether Xray needs the change.
func followReverseTag(oldTag, newTag string) (bool, error) {
	oldTag, newTag = strings.TrimSpace(oldTag), strings.TrimSpace(newTag)
	if oldTag == "" || newTag == "" || oldTag == newTag {
		return false, nil
	}
	portals, err := reversePortals()
	if err != nil {
		return false, err
	}
	renamed := false
	for _, p := range portals {
		if p.NodeId != 0 {
			continue
		}
		if p.Tag == oldTag {
			return false, nil
		}
		renamed = renamed || p.Tag == newTag
	}
	if !renamed {
		return false, nil
	}
	inTemplate, err := (&XraySettingService{}).propagateOutboundTagRename(oldTag, newTag)
	if err != nil {
		return false, fmt.Errorf("the reverse tag is now %q, but the Xray config still names %q: %w", newTag, oldTag, err)
	}
	inRows, err := renameStoredExits(oldTag, newTag)
	if err != nil {
		return inTemplate, fmt.Errorf("the reverse tag is now %q, but some connections still name %q: %w", newTag, oldTag, err)
	}
	return inTemplate || inRows, nil
}

// renameStoredExits covers the exits kept outside the Xray template: the panel, nodes, tunnels and MTProto.
func renameStoredExits(oldTag, newTag string) (changed bool, err error) {
	settings := &SettingService{}
	egress, err := settings.GetPanelOutbound()
	if err != nil {
		return false, err
	}
	if egress == oldTag {
		if err := settings.SetPanelOutbound(newTag); err != nil {
			return false, err
		}
		changed = true
	}
	err = database.GetDB().Transaction(func(tx *gorm.DB) error {
		nodes := tx.Model(&model.Node{}).Where("outbound_tag = ?", oldTag).Update("outbound_tag", newTag)
		if nodes.Error != nil {
			return nodes.Error
		}
		tunnels := tx.Model(&model.ServerTunnel{}).Where("exit_outbound = ?", oldTag).Update("exit_outbound", newTag)
		if tunnels.Error != nil {
			return tunnels.Error
		}
		changed = changed || nodes.RowsAffected+tunnels.RowsAffected > 0

		var inbounds []model.Inbound
		if err := tx.Select("id", "settings").Where("protocol = ? AND node_id IS NULL", model.MTProto).Find(&inbounds).Error; err != nil {
			return err
		}
		for _, in := range inbounds {
			stored := map[string]any{}
			if json.Unmarshal([]byte(in.Settings), &stored) != nil || stored["outboundTag"] != oldTag {
				continue
			}
			stored["outboundTag"] = newTag
			raw, err := json.MarshalIndent(stored, "", "  ")
			if err != nil {
				return err
			}
			if err := tx.Model(&model.Inbound{}).Where("id = ?", in.Id).Update("settings", string(raw)).Error; err != nil {
				return err
			}
			changed = true
		}
		return nil
	})
	return changed, err
}

func (s *XraySettingService) propagateOutboundTagRename(oldTag, newTag string) (bool, error) {
	template, err := s.GetXrayConfigTemplate()
	if err != nil {
		return false, err
	}
	updated, changed, err := mutateXrayTemplateRouting(template, func(cfg map[string]any) bool {
		mutated := false
		rename := func(holder map[string]any, key string) {
			if holder[key] == oldTag {
				holder[key] = newTag
				mutated = true
			}
		}
		routing, _ := cfg["routing"].(map[string]any)
		for _, rule := range objects(routing["rules"]) {
			rename(rule, "outboundTag")
		}
		for _, balancer := range objects(routing["balancers"]) {
			rename(balancer, "fallbackTag")
			selector, _ := balancer["selector"].([]any)
			for i, tag := range selector {
				if tag == oldTag {
					selector[i] = newTag
					mutated = true
				}
			}
		}
		for _, outbound := range objects(cfg["outbounds"]) {
			stream, _ := outbound["streamSettings"].(map[string]any)
			sockopt, _ := stream["sockopt"].(map[string]any)
			rename(sockopt, "dialerProxy")
		}
		geodata, _ := cfg["geodata"].(map[string]any)
		rename(geodata, "outbound")
		return mutated
	})
	if err != nil || !changed {
		return false, err
	}
	return true, s.SaveXraySetting(updated)
}

func objects(list any) []map[string]any {
	items, _ := list.([]any)
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		if object, ok := item.(map[string]any); ok {
			out = append(out, object)
		}
	}
	return out
}
