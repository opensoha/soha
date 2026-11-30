export const portalOnboardingKeys = {
  all: ['provider-portal', 'onboarding'] as const,
  detail: () => [...portalOnboardingKeys.all, 'detail'] as const,
  mutation: (action: string) => [...portalOnboardingKeys.all, 'mutation', action] as const,
}
