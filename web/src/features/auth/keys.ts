export const authKeys = {
  providers: () => ['auth-providers'] as const,
  loginOptions: () => ['auth-login-options'] as const,
  browserHandoff: (handoffId: string) => ['browser-handoff', handoffId] as const,
  profile: () => ['auth-profile'] as const,
  profileIdentityProviders: () => ['auth-profile', 'identity-providers'] as const,
  cliSessions: () => ['auth-profile', 'cli-sessions'] as const,
  cliSessionPage: (userId: string, cursor: string) =>
    ['auth-profile', 'cli-sessions', userId, cursor] as const,
  authorizedApps: () => ['auth-profile', 'authorized-apps'] as const,
  profileGatewayTokens: () => ['ai-gateway', 'personal-access-tokens'] as const,
}
