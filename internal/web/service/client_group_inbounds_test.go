package service

import (
	"reflect"
	"sort"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

type groupFixture struct {
	svc        *ClientService
	inboundSvc *InboundService
	source     *model.Inbound
	first      *model.Inbound
	second     *model.Inbound
}

// groupFixtureWithMembers seeds three clients on one inbound and puts alice and bob in the group "vip".
func groupFixtureWithMembers(t *testing.T) groupFixture {
	t.Helper()
	setupBulkDB(t)
	f := groupFixture{svc: &ClientService{}, inboundSvc: &InboundService{}}
	clients := []model.Client{
		{Email: "alice@x", ID: "11111111-1111-1111-1111-111111111111", SubID: "sa", Enable: true},
		{Email: "bob@x", ID: "22222222-2222-2222-2222-222222222222", SubID: "sb", Enable: true},
		{Email: "carol@x", ID: "33333333-3333-3333-3333-333333333333", SubID: "sc", Enable: true},
	}
	f.source = mkInbound(t, 21001, model.VLESS, clientsSettings(t, clients))
	f.first = mkInbound(t, 21002, model.VLESS, `{"clients":[]}`)
	f.second = mkInbound(t, 21003, model.VLESS, `{"clients":[]}`)
	if err := f.svc.SyncInbound(nil, f.source.Id, clients); err != nil {
		t.Fatalf("seed clients: %v", err)
	}
	if _, err := f.svc.AddToGroup([]string{"alice@x", "bob@x"}, "vip"); err != nil {
		t.Fatalf("AddToGroup: %v", err)
	}
	return f
}

func (f groupFixture) emailsOn(t *testing.T, inboundId int) []string {
	t.Helper()
	list, err := f.svc.ListForInbound(nil, inboundId)
	if err != nil {
		t.Fatalf("ListForInbound(%d): %v", inboundId, err)
	}
	out := sortedEmails(list)
	sort.Strings(out)
	return out
}

func TestSavingAGroupsInboundsNamesTheClientsThenAttachesAndDetachesThemAndKeepsTheList(t *testing.T) {
	f := groupFixtureWithMembers(t)

	plan, err := f.svc.PlanGroupInbounds("vip", []int{f.first.Id})
	if err != nil {
		t.Fatalf("PlanGroupInbounds: %v", err)
	}
	wantAdd := []GroupInboundChange{{InboundId: f.first.Id, Emails: []string{"alice@x", "bob@x"}}}
	if !reflect.DeepEqual(plan.Add, wantAdd) || len(plan.Remove) != 0 {
		t.Fatalf("plan = %+v, want add %+v and nothing to remove", plan, wantAdd)
	}
	if got := f.emailsOn(t, f.first.Id); len(got) != 0 {
		t.Fatalf("a plan attached %v, want it to change nothing", got)
	}

	if _, err := f.svc.SetGroupInbounds(f.inboundSvc, "vip", []int{f.first.Id}); err != nil {
		t.Fatalf("SetGroupInbounds: %v", err)
	}
	if got, want := f.emailsOn(t, f.first.Id), []string{"alice@x", "bob@x"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("on the inbound: %v, want %v (carol is not in the group)", got, want)
	}

	plan, err = f.svc.PlanGroupInbounds("vip", nil)
	if err != nil {
		t.Fatalf("PlanGroupInbounds (empty): %v", err)
	}
	wantRemove := []GroupInboundChange{{InboundId: f.first.Id, Emails: []string{"alice@x", "bob@x"}}}
	if !reflect.DeepEqual(plan.Remove, wantRemove) || len(plan.Add) != 0 {
		t.Fatalf("plan = %+v, want remove %+v and nothing to add", plan, wantRemove)
	}
	if _, err := f.svc.SetGroupInbounds(f.inboundSvc, "vip", nil); err != nil {
		t.Fatalf("SetGroupInbounds (empty): %v", err)
	}
	if got := f.emailsOn(t, f.first.Id); len(got) != 0 {
		t.Fatalf("still on the inbound after the group dropped it: %v", got)
	}
	groups, err := f.svc.ListGroups()
	if err != nil {
		t.Fatalf("ListGroups: %v", err)
	}
	for _, g := range groups {
		if g.Name == "vip" && len(g.InboundIds) != 0 {
			t.Fatalf("group still lists inbounds %v", g.InboundIds)
		}
	}
}

func TestAClientAddedToAGroupLaterGetsItsInboundsAndKeepsThemWhenItLeaves(t *testing.T) {
	f := groupFixtureWithMembers(t)
	if _, err := f.svc.SetGroupInbounds(f.inboundSvc, "vip", []int{f.first.Id, f.second.Id}); err != nil {
		t.Fatalf("SetGroupInbounds: %v", err)
	}

	if _, _, err := f.svc.AddToGroupWithInbounds(f.inboundSvc, []string{"carol@x"}, "vip"); err != nil {
		t.Fatalf("AddToGroupWithInbounds: %v", err)
	}
	for _, id := range []int{f.first.Id, f.second.Id} {
		if got, want := f.emailsOn(t, id), []string{"alice@x", "bob@x", "carol@x"}; !reflect.DeepEqual(got, want) {
			t.Fatalf("inbound %d holds %v, want %v", id, got, want)
		}
	}

	if _, err := f.svc.RemoveFromGroup([]string{"carol@x"}); err != nil {
		t.Fatalf("RemoveFromGroup: %v", err)
	}
	if got := f.emailsOn(t, f.first.Id); !reflect.DeepEqual(got, []string{"alice@x", "bob@x", "carol@x"}) {
		t.Fatalf("leaving the group detached carol: %v", got)
	}
}

func TestAClientCreatedInAGroupGetsTheGroupsInboundsToo(t *testing.T) {
	f := groupFixtureWithMembers(t)
	if _, err := f.svc.SetGroupInbounds(f.inboundSvc, "vip", []int{f.first.Id}); err != nil {
		t.Fatalf("SetGroupInbounds: %v", err)
	}

	payload := &ClientCreatePayload{
		Client: model.Client{
			Email: "dave@x", ID: "44444444-4444-4444-4444-444444444444", SubID: "sd", Enable: true, Group: "vip",
		},
		InboundIds: []int{f.source.Id},
	}
	if _, err := f.svc.Create(f.inboundSvc, payload); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if got, want := f.emailsOn(t, f.first.Id), []string{"alice@x", "bob@x", "dave@x"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("the group's inbound holds %v, want %v", got, want)
	}
}

func TestAnInboundThatNoLongerExistsDropsOutOfTheGroupsList(t *testing.T) {
	f := groupFixtureWithMembers(t)
	if _, err := f.svc.SetGroupInbounds(f.inboundSvc, "vip", []int{f.first.Id}); err != nil {
		t.Fatalf("SetGroupInbounds: %v", err)
	}
	if err := database.GetDB().Delete(&model.Inbound{}, f.first.Id).Error; err != nil {
		t.Fatalf("delete inbound: %v", err)
	}

	groups, err := f.svc.ListGroups()
	if err != nil {
		t.Fatalf("ListGroups: %v", err)
	}
	for _, g := range groups {
		if g.Name == "vip" && len(g.InboundIds) != 0 {
			t.Fatalf("group lists the deleted inbound: %v", g.InboundIds)
		}
	}
	if _, _, err := f.svc.AddToGroupWithInbounds(f.inboundSvc, []string{"carol@x"}, "vip"); err != nil {
		t.Fatalf("a deleted inbound in the list broke adding a client: %v", err)
	}
}
