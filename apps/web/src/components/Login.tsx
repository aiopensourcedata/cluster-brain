import { useState } from "react";
import { Button, TextField } from "@radix-ui/themes";
import { BrainCircuit, ArrowUpRight, ShieldCheck } from "lucide-react";
export function Login({ onConnect }: { onConnect: (token: string) => void }) {
  const [draft, setDraft] = useState("");
  return (
    <div className="login">
      <div className="login-card">
        <div className="brand-mark">
          <BrainCircuit size={32} />
        </div>
        <h1>Cluster Brain</h1>
        <p>Sign in to inspect your Kubernetes cluster.</p>
        <form
          onSubmit={(e) => {
            e.preventDefault();
            onConnect(draft.trim());
            setDraft("");
          }}
        >
          <label htmlFor="token">Operator access token</label>
          <TextField.Root
            id="token"
            size="3"
            type="password"
            autoComplete="off"
            value={draft}
            onChange={(e) => setDraft(e.target.value)}
            required
          />
          <Button size="3" type="submit">
            Connect to cluster <ArrowUpRight size={16} />
          </Button>
        </form>
        <small>
          <ShieldCheck size={15} /> Your token is stored in memory for this tab.
        </small>
      </div>
    </div>
  );
}
