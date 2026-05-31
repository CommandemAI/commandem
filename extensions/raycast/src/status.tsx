import { List, Icon, Color, showToast, Toast } from "@raycast/api";
import { useEffect, useState } from "react";
import { polarisJSON, Project } from "./utils";

export default function Command() {
  const [projects, setProjects] = useState<Project[] | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    polarisJSON("status")
      .then((data) => {
        const all: Project[] = data?.sources?.polaris || [];
        setProjects(all);
      })
      .catch((err) => {
        setError(err.message);
        showToast({ style: Toast.Style.Failure, title: "Failed to load status", message: err.message });
      });
  }, []);

  if (error) {
    return (
      <List>
        <List.EmptyView title="Error" description={error} icon={Icon.ExclamationMark} />
      </List>
    );
  }

  const attention = projects?.filter((p) => p.bucket === "attention") || [];
  const active = projects?.filter((p) => p.bucket === "active") || [];
  const idle = projects?.filter((p) => p.bucket === "quiet" || p.bucket === "idle") || [];

  return (
    <List isLoading={projects === null} searchBarPlaceholder="Filter projects...">
      <List.Section title="Needs Attention" subtitle={`${attention.length}`}>
        {attention.map((p) => (
          <List.Item
            key={p.name}
            title={p.name}
            subtitle={p.suggest || p.summary}
            accessories={p.tags ? [{ text: p.tags }] : []}
            icon={{ source: Icon.Warning, tintColor: Color.Orange }}
          />
        ))}
      </List.Section>
      <List.Section title="Active" subtitle={`${active.length}`}>
        {active.map((p) => (
          <List.Item
            key={p.name}
            title={p.name}
            subtitle={p.summary}
            accessories={p.git_branch ? [{ text: p.git_branch }] : []}
            icon={{ source: Icon.Circle, tintColor: Color.Blue }}
          />
        ))}
      </List.Section>
      <List.Section title="Idle" subtitle={`${idle.length}`}>
        {idle.map((p) => (
          <List.Item
            key={p.name}
            title={p.name}
            subtitle={p.summary}
            accessories={p.git_branch ? [{ text: p.git_branch }] : []}
            icon={{ source: Icon.Circle, tintColor: Color.SecondaryText }}
          />
        ))}
      </List.Section>
    </List>
  );
}
