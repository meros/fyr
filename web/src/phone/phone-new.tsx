// Decision 0049 (Pillar 5.2): Phone New thread screen backed by the shared flat NewThreadFormView.

import { useCommands, useNav, useView } from "../app/shell-context.tsx";
import { NewThreadFormView } from "../features/new-thread/new-thread-view.tsx";

export function MNew() {
  const { store, profiles, filters } = useView();
  const nav = useNav();
  const { actions, projectActions } = useCommands();
  return (
    <NewThreadFormView
      onAddProject={projectActions.add}
      projects={store.projects}
      projectGroups={store.projectGroups}
      groupProviders={store.groupProvidersByHost}
      profiles={profiles}
      hosts={store.hostList}
      threads={Object.values(store.threads)}
      projectFilter={filters.sel.project}
      clockOffset={store.clockOffset}
      onClose={nav.back}
      onCreate={actions.create}
      onNewProject={(name, folder, host, groupId) => projectActions.create(name, folder, [], host, groupId)}
    />
  );
}
