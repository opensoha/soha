import { providerPortalApi } from './api'
export { decodeBase64Url, encodeBase64Url, requestPasskeyAssertion } from './shared/webauthn'

// Public feature surface for step-up and personal security settings consumers.
export const providerPortalMFA = {
  credentials: providerPortalApi.mfaCredentials,
  revoke: providerPortalApi.revokeMFACredential,
  beginTOTP: providerPortalApi.beginTOTPEnrollment,
  beginRecovery: providerPortalApi.beginRecoveryChallenge,
  verify: providerPortalApi.verifyMFAChallenge,
  beginPasskeyEnroll: providerPortalApi.beginWebAuthnEnrollment,
  beginPasskey: () => providerPortalApi.beginWebAuthnAuthentication({ purpose: 'step_up' }),
  verifyPasskey: providerPortalApi.verifyWebAuthnChallenge,
  regenerateRecoveryCodes: providerPortalApi.regenerateRecoveryCodes,
  stepUp: providerPortalApi.stepUpMFA,
}
