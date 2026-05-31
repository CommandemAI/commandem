import { exec } from "child_process";
import { promisify } from "util";

const execAsync = promisify(exec);

// polarisJSON runs a polaris subcommand with --json and parses the output.
// Assumes `polaris` is on $PATH (go install puts it in $GOBIN).
export async function polarisJSON(args: string): Promise<any> {
  const { stdout } = await execAsync(`polaris ${args} --json`, {
    env: { ...process.env, PATH: `${process.env.HOME}/go/bin:${process.env.PATH}` },
    timeout: 10000,
  });
  return JSON.parse(stdout);
}

// polarisExec runs a polaris subcommand without capturing JSON output.
export async function polarisExec(args: string): Promise<string> {
  const { stdout } = await execAsync(`polaris ${args}`, {
    env: { ...process.env, PATH: `${process.env.HOME}/go/bin:${process.env.PATH}` },
    timeout: 30000,
  });
  return stdout;
}

// Project represents a single project from polaris status --json.
export interface Project {
  name: string;
  working_dir: string;
  bucket: string;
  summary: string;
  tags: string;
  suggest: string;
  git_branch?: string;
  git_dirty?: boolean;
  git_ahead?: number;
  git_behind?: number;
}

// StatusResponse is the shape of polaris status --json output.
export interface StatusResponse {
  sources: {
    polaris: Project[];
  };
}
