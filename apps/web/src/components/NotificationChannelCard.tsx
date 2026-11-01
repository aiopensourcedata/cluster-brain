import type { ReactNode } from "react";
import { Badge, Button, Checkbox, Switch } from "@radix-ui/themes";
import { ChevronDown, MessageSquare, Send } from "lucide-react";

type Props = {
  channel: "telegram" | "teams" | "slack" | "discord" | "custom" | "signal";
  enabled: boolean;
  configured: boolean;
  editable: boolean;
  clearing: boolean;
  testEnabled: boolean;
  deliveryStatus: string;
  onEnabledChange: (value: boolean) => void;
  onClearChange: (value: boolean) => void;
  onTest: () => void;
  children: ReactNode;
};
export function NotificationChannelCard({
  channel,
  enabled,
  configured,
  editable,
  clearing,
  testEnabled,
  deliveryStatus,
  onEnabledChange,
  onClearChange,
  onTest,
  children,
}: Props) {
  const telegram = channel === "telegram",
    label = {
      telegram: "Telegram",
      teams: "Teams",
      slack: "Slack",
      discord: "Discord",
      custom: "Custom webhook",
      signal: "Signal",
    }[channel];
  return (
    <section
      className={`panel channel-card ${enabled ? "channel-selected" : ""}`}
      aria-labelledby={`${channel}-heading`}
    >
      <div className="channel-heading">
        <span className={`channel-icon ${channel}-icon`}>
          {telegram ? <Send size={22} /> : <MessageSquare size={22} />}
        </span>
        <div>
          <h3 id={`${channel}-heading`}>
            {channel === "teams" ? "Microsoft Teams" : label}
          </h3>
          <p>
            {telegram
              ? "Messages to a chat or channel"
              : channel === "teams"
                ? "Alerts through Workflows"
                : "Alerts to your team channel"}
          </p>
        </div>
        <Switch
          aria-label={`Send to ${label}`}
          checked={enabled}
          disabled={!editable}
          onCheckedChange={onEnabledChange}
        />
      </div>
      {children}
      {configured && (
        <details className="channel-management">
          <summary>
            Manage saved connection
            <ChevronDown size={14} />
          </summary>
          <label className="check-label">
            <Checkbox
              checked={clearing}
              disabled={!editable}
              onCheckedChange={(v) => onClearChange(v === true)}
            />{" "}
            Remove stored {telegram ? "Telegram token" : `${label} webhook`} on
            save
          </label>
        </details>
      )}
      <div className="channel-footer">
        <div>
          <Badge color={configured ? "teal" : "gray"}>
            {configured ? "Credentials saved" : "Not configured"}
          </Badge>
          <span>{deliveryStatus}</span>
        </div>
        <Button
          type="button"
          size="2"
          variant="soft"
          title={
            !testEnabled
              ? "Enable and save this channel before testing"
              : undefined
          }
          disabled={!testEnabled}
          onClick={onTest}
        >
          Test {label}
        </Button>
      </div>
    </section>
  );
}
