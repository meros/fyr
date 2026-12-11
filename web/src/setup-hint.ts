// V0.tailscale-operator-hint: Tailscale refuses `serve` from a user that is not its operator.
// The note on the host setup card then names the one command that fixes it, and explains common non-Tailscale failures.
export const TAILSCALE_OPERATOR_FIX = "sudo tailscale set --operator=$USER";

export interface SetupGuidance {
  text: string;
  cmd?: string;
}

export function setupErrorHint(error: string): string | null {
  return /tailscale serve/i.test(error) && /401|must be root, or be an operator/i.test(error) ? TAILSCALE_OPERATOR_FIX : null;
}

export function setupErrorGuidance(error: string): SetupGuidance | null {
  const op = setupErrorHint(error);
  if (op) return { text: "Run this on the host, then press Check now:", cmd: op };
  if (/tailscale serve/i.test(error) && /not enabled|https.*disabled|serve.*disabled/i.test(error)) {
    return { text: "Enable Serve and HTTPS certificates in the Tailscale admin console, then press Check now." };
  }
  if (/permission denied \(publickey\)|host key verification/i.test(error)) {
    return { text: "Configure GitHub git credentials on this host, then press Check now:", cmd: "gh auth setup-git" };
  }
  if (/(gh repo|github|could not (list|clone))/i.test(error) && /not logged in|authentication|auth login|401|403|permission|scope/i.test(error)) {
    return { text: "Sign in to GitHub in the GitHub step or run this on the host, then press Check now:", cmd: "gh auth login" };
  }
  if (/could not resolve|no such host|connection refused|network is unreachable|timed out/i.test(error)) {
    return { text: "Check the host's network connection and press Check now." };
  }
  return null;
}
