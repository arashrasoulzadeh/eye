"use client";
import { useConfirm } from "@/components/useConfirm";
import { Section, PageHeader, Button, Input, Label, Select, Dialog } from "@/components/DesignSystem";

import { useCallback, useEffect, useRef, useState } from "react";
import { api, AdminTeam, AdminTeamMember, AdminUser, ApiError } from "@/lib/api";

import { translate, useLanguage } from "@/components/LanguageContext";
import { useToast } from "@/components/Toast";
import { DataTable, Column, TableQuery } from "@/components/DataTable";

export default function AdminTeamsPage() {
  const { confirm, confirmation } = useConfirm();
  const { language } = useLanguage();
  const t = (value: string) => translate(value, language);
  const [dialog, setDialog] = useState<"create" | "rename" | null>(null);
  const [teams, setTeams] = useState<AdminTeam[]>([]),
    [total, setTotal] = useState(0),
    [users, setUsers] = useState<AdminUser[]>([]),
    [members, setMembers] = useState<AdminTeamMember[]>([]),
    [selected, setSelected] = useState(""),
    [name, setName] = useState(""),
    [userID, setUserID] = useState(""),
    [role, setRole] = useState("viewer"),
    [loading, setLoading] = useState(true),
    [error, setError] = useState("");
  const { push } = useToast();
  const selectedRef = useRef("");
  const queryRef = useRef<TableQuery | undefined>(undefined);
  const requestRef = useRef(0);
  const load = useCallback(
    async (query?: TableQuery) => {
      if (query) queryRef.current = query;
      query = queryRef.current;
      const request = ++requestRef.current;
      setLoading(true);
      try {
        const [page, nextUsers] = await Promise.all([
          api.adminTeams.listPage({
            filter: query?.filter,
            dir: query?.sortDir,
            limit: 10,
            offset: (query?.page ?? 0) * 10,
          }),
          api.adminUsers.list(),
        ]);
        if (request !== requestRef.current) return;
        setTeams(page.items);
        setTotal(page.total);
        setUsers(nextUsers);
        const teamID = page.items.some((team) => team.id === selectedRef.current) ? selectedRef.current : page.items[0]?.id || "";
        selectedRef.current = teamID;
        setSelected(teamID);
        if (teamID) {
          const rows = await api.adminTeams.members(teamID);
          if (selectedRef.current === teamID && request === requestRef.current) setMembers(rows);
        } else setMembers([]);
        setError("");
      } catch (e) {
        setError(e instanceof ApiError ? e.message : "Failed to load teams");
      } finally {
        if (request === requestRef.current) setLoading(false);
      }
    },
    [],
  );
  useEffect(() => {
    void load();
  }, [load]);
  async function selectTeam(id: string) {
    selectedRef.current = id;
    setSelected(id);
    setMembers([]);
    setUserID("");
    try {
      const rows = await api.adminTeams.members(id);
      if (selectedRef.current === id) setMembers(rows);
    } catch (e) {
      setError(e instanceof ApiError ? e.message : "Failed to load team members");
    }
  }
  async function createTeam() {
    if (!name.trim()) return;
    try {
      const team = await api.adminTeams.create(name.trim());
      setName("");
      setDialog(null);
      setTeams((items) => [team, ...items]);
      selectedRef.current = team.id;
      setSelected(team.id);
      setMembers([]);
      push("success", "Team created");
    } catch (e) {
      push("error", e instanceof ApiError ? e.message : "Failed to create team");
    }
  }
  async function addMember() {
    if (!selected || !userID) return;
    try {
      const member = await api.adminTeams.addMember(selected, userID, role);
      setMembers((items) => [member, ...items.filter((item) => item.user_id !== member.user_id)]);
      push("success", "Member added");
    } catch (e) {
      push("error", e instanceof ApiError ? e.message : "Failed to add member");
    }
  }
  async function renameTeam() {
    if (!selected || !name.trim()) return;
    try {
      const team = await api.adminTeams.update(selected, name.trim());
      setTeams((items) => items.map((item) => (item.id === team.id ? team : item)));
      setName("");
      setDialog(null);
      push("success", "Team renamed");
    } catch (e) {
      push("error", e instanceof ApiError ? e.message : "Failed to rename team");
    }
  }
  async function deleteTeam() {
    if (!selected || !await confirm({ title: "Delete this team and all memberships?", description: teams.find(team => team.id === selected)?.name || selected, confirmLabel: "Delete", danger: true })) return;
    try {
      await api.adminTeams.delete(selected);
      setTeams((items) => items.filter((item) => item.id !== selected));
      selectedRef.current = "";
      setSelected("");
      setMembers([]);
      push("success", "Team deleted");
    } catch (e) {
      push("error", e instanceof ApiError ? e.message : "Failed to delete team");
    }
  }
  async function removeMember(id: string) {
    if (!selected || !await confirm({ title: "Remove this member from the team?", description: (user(id)?.name || user(id)?.email || id) + " · " + (teams.find(team => team.id === selected)?.name || selected), confirmLabel: "Remove", danger: true })) return;
    try {
      await api.adminTeams.removeMember(selected, id);
      setMembers((items) => items.filter((item) => item.user_id !== id));
      push("success", "Member removed");
    } catch (e) {
      push("error", e instanceof ApiError ? e.message : "Failed to remove member");
    }
  }
  const user = (id: string) => users.find((item) => item.id === id);
  const columns: Column<AdminTeam>[] = [
    {
      key: "name",
      header: "Team",
      render: (team) => (
        <button
          type="button"
          onClick={() => void selectTeam(team.id)}
          className="font-medium text-accent hover:underline"
        >
          {team.name}
        </button>
      ),
      sortValue: (team) => team.name,
    },
    {
      key: "created",
      header: "Created",
      render: (team) => new Date(team.created_at * 1000).toLocaleString(),
      sortValue: (team) => team.created_at,
    },
    {
      key: "actions",
      header: "Actions",
      render: (team) => (
        <div className="flex justify-end gap-2">
          <Button variant="secondary" onClick={() => void selectTeam(team.id)}>
            Members
          </Button>
          {selected === team.id && (
            <>
              <Button variant="secondary" onClick={() => { setName(team.name); setDialog("rename"); }}>
                Rename
              </Button>
              <Button variant="danger" onClick={() => void deleteTeam()}>
                Delete
              </Button>
            </>
          )}
        </div>
      ),
    },
  ];
  return (
    <div>
      <div className="flex items-end justify-between gap-4">
        {confirmation}
        <PageHeader
          title={<>Admin Teams</>}
          description={<>Group workspace users and assign team-scoped roles.</>}
        />
        <Button variant="secondary" onClick={() => void load()} loading={loading}>
          Refresh
        </Button>
      </div>
      {error && (
        <p className="mt-4 rounded border border-danger/30 bg-danger/5 p-3 text-sm text-danger">{error}</p>
      )}
      <div className="mt-4 flex justify-end">
        <Button onClick={() => { setName(""); setDialog("create"); }}>{t("Create team")}</Button>
      </div>
      {dialog && <Dialog title={t(dialog === "create" ? "Create team" : "Rename team")} onClose={() => setDialog(null)} compact>
        <div className="space-y-3">
          <Label>{t("Team name")}</Label>
          <Input value={name} onChange={(e) => setName(e.target.value)} />
          <div className="flex justify-end gap-2">
            <Button variant="secondary" onClick={() => setDialog(null)}>{t("Cancel")}</Button>
            <Button disabled={!name.trim()} onClick={() => void (dialog === "create" ? createTeam() : renameTeam())}>
              {t(dialog === "create" ? "Create" : "Save changes")}
            </Button>
          </div>
        </div>
      </Dialog>}
      <Section title={`Teams (${total})`} className="mt-6">
        <DataTable
          columns={columns}
          rows={teams}
          rowKey={(team) => team.id}
          emptyMessage="No teams yet."
          loading={loading}
          serverSide
          totalRows={total}
          defaultSortKey="created"
          onQueryChange={(query) => void load(query)}
        />
      </Section>
      <Section title={selected ? `Members (${members.length})` : "Select a team"} className="mt-6">
        {selected && (
          <div className="grid gap-3 border-b border-border p-4 md:grid-cols-[1fr_1fr_auto]">
            <div>
              <Label>User</Label>
              <Select searchable value={userID} onChange={(e) => setUserID(e.target.value)}>
                <option value="">Select user</option>
                {users.map((item) => (
                  <option key={item.id} value={item.id}>
                    {item.name || item.email}
                  </option>
                ))}
              </Select>
            </div>
            <div>
              <Label>Team role</Label>
              <Select value={role} onChange={(e) => setRole(e.target.value)}>
                <option value="viewer">Viewer</option>
                <option value="analyst">Analyst</option>
                <option value="editor">Editor</option>
                <option value="admin">Admin</option>
              </Select>
            </div>
            <div className="flex items-end">
              <Button onClick={() => void addMember()} disabled={!userID}>
                Add member
              </Button>
            </div>
          </div>
        )}
        <div className="divide-y divide-border">
          {members.length === 0 ? (
            <p className="p-5 text-sm text-fg-muted">No members in this team.</p>
          ) : (
            members.map((member) => (
              <div key={member.user_id} className="flex items-center justify-between p-5 text-sm">
                <span>{user(member.user_id)?.name || user(member.user_id)?.email || member.user_id}</span>
                <div className="flex items-center gap-2">
                  <span className="rounded bg-accent/10 px-2 py-1 text-xs text-accent">{member.role}</span>
                  <Button variant="danger" onClick={() => void removeMember(member.user_id)}>
                    Remove
                  </Button>
                </div>
              </div>
            ))
          )}
        </div>
      </Section>
    </div>
  );
}
