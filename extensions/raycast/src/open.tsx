import { List, Action, ActionPanel, Icon, Color, showToast, Toast } from "@raycast/api";
import { useEffect, useState } from "react";
import { polarisJSON, polarisExec, Project } from "./utils";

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
        showToast({ style: Toast.Style.Failure, title: "Failed to load projects", message: err.message });
      });
  }, []);

  if (error) {
    return (
      <List>
        <List.EmptyView title="Error" description={error} icon={Icon.ExclamationMark} />
      </List>
    );
  }

  async function openProject(name: string, target: "claude" | "code" | "terminal") {
    try {
      const flag = target === "code" ? " --code" : target === "terminal" ? " --terminal" : "";
      await polarisExec(`open ${name}${flag}`);
      showToast({ style: Toast.Style.Success, title: `Opened ${name}`, message: `in ${target}` });
    } catch (err: any) {
      showToast({ style: Toast.Style.Failure, title: "Open failed", message: err.message });
    }
  }

  function bucketIcon(bucket: string) {
    if (bucket === "attention") return { source: Icon.Warning, tintColor: Color.Orange };
    if (bucket === "active") return { source: Icon.Circle, tintColor: Color.Blue };
    return { source: Icon.Circle, tintColor: Color.SecondaryText };
  }

  return (
    <List isLoading={projects === null} searchBarPlaceholder="Search projects to open...">
      {projects?.map((p) => (
        <List.Item
          key={p.name}
          title={p.name}
          subtitle={p.summary}
          accessories={p.git_branch ? [{ text: p.git_branch }] : []}
          icon={bucketIcon(p.bucket)}
          actions={
            <ActionPanel>
              <Action title="Open in Claude" icon={Icon.Terminal} onAction={() => openProject(p.name, "claude")} />
              <Action title="Open in VS Code" icon={Icon.Code} onAction={() => openProject(p.name, "code")} />
              <Action title="Open in Terminal" icon={Icon.Window} onAction={() => openProject(p.name, "terminal")} />
            </ActionPanel>
          }
        />
      ))}
    </List>
  );
}
