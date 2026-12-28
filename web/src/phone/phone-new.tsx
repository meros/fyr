// Decision 0049 (Pillar 5.2), Decision 0054 (Phase 3): Phone New thread / workspace screen backed by shared flat NewThreadFormView.

import { useGoals } from "../app/app-goals.tsx";
import { useCommands, useNav, useView } from "../app/shell-context.tsx";
import { NewThreadFormView } from "../features/new-thread/new-thread-view.tsx";

export function MNew(p: { goalId?: string; asLead?: boolean }) {
  const { store, profiles, filters } = useView();
  const nav = useNav();
  const { actions, projectActions } = useCommands();
  const goals = useGoals();
  const wsGoal = p.goalId ? store.goals.find((g) => g.id === p.goalId) : undefined;
  const capabilities = Object.fromEntries(Object.entries(store.hosts).map(([h, hs]) => [h, hs.capabilities]));
  return (
    <NewThreadFormView
      onAddProject={projectActions.add}
      projects={store.projects}
      projectGroups={store.projectGroups}
      groupProviders={store.groupProvidersByHost}
      profiles={profiles}
      hosts={store.hostList}
      threads={Object.values(store.threads)}
      goals={store.goals}
      stacks={store.stacks}
      capabilities={capabilities}
      projectFilter={filters.sel.project}
      clockOffset={store.clockOffset}
      workspace={wsGoal ? { goal: wsGoal, asLead: p.asLead } : undefined}
      onClose={nav.back}
      onCreate={actions.create}
      onCreateWorkspace={async (host, title, projects, stackId) => {
        const id = await goals.createWorkspace(host, title, projects, stackId);
        if (!id) return "Could not create the workspace";
        nav.replace({ screen: { name: "goal", id }, sheet: null });
        return null;
      }}
      onNewProject={(name, folder, host, groupId) => projectActions.create(name, folder, [], host, groupId)}
    />
  );
}
