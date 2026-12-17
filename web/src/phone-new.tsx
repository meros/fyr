// Decision 0049 (Pillar 5.2): Phone New thread screen backed by the shared flat NewThreadFormView.

import { type PhoneProps } from "./phone-header.tsx";
import { NewThreadFormView } from "./new-thread-view.tsx";

export function MNew(p: PhoneProps) {
  return (
    <NewThreadFormView
      phone
      onAddProject={p.projectActions.add}
      projects={p.store.projects}
      projectGroups={p.store.projectGroups}
      groupProviders={p.store.groupProvidersByHost}
      profiles={p.profiles}
      hosts={p.store.hostList}
      threads={Object.values(p.store.threads)}
      projectFilter={p.filters.sel.project}
      clockOffset={p.store.clockOffset}
      onClose={p.nav.back}
      onCreate={p.actions.create}
      onNewProject={(name, folder, host, groupId) => p.projectActions.create(name, folder, [], host, groupId)}
    />
  );
}
