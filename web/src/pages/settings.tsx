import { ArrowsClockwiseIcon, SignOutIcon } from "@phosphor-icons/react";
import { Button, Grid, Surface, Text } from "@cloudflare/kumo";
import { useIsFetching } from "@tanstack/react-query";

import { adminKeys } from "@/admin/query";
import { AppPageHeader } from "@/components/app-page-header";

export function SettingsPage({
  authDisabled,
  logout,
  refresh
}: {
  authDisabled: boolean;
  logout: () => void;
  refresh: () => void;
}) {
  const refreshing = useIsFetching({ queryKey: adminKeys.root }) > 0;

  return (
    <div className="flex min-h-full flex-col bg-kumo-canvas">
      <AppPageHeader title="Settings" />
      <div className="w-full grow bg-kumo-canvas">
        <div className="mx-auto w-full max-w-[1400px] px-4 pb-8">
          <Grid variant="2up" gap="base">
            <Surface id="admin-session" className="rounded-lg p-5 scroll-mt-4">
              <Text variant="heading3" as="h2">
                Session
              </Text>
              <p className="mt-2 text-sm text-kumo-subtle">
                {authDisabled ? "Admin authentication is disabled." : "Signed in with a secure session cookie."}
              </p>
              {!authDisabled ? (
                <div className="mt-4">
                  <Button type="button" variant="secondary-destructive" icon={SignOutIcon} onClick={logout}>
                    Sign out
                  </Button>
                </div>
              ) : null}
            </Surface>

            <Surface className="rounded-lg p-5">
              <Text variant="heading3" as="h2">
                Data
              </Text>
              <div className="mt-4">
                <Button
                  variant="secondary"
                  icon={ArrowsClockwiseIcon}
                  loading={refreshing}
                  onClick={() => refresh()}
                >
                  Refresh data
                </Button>
              </div>
            </Surface>
          </Grid>
        </div>
      </div>
    </div>
  );
}
