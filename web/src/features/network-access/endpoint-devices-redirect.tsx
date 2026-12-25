import { Navigate } from 'react-router-dom'

export default function EndpointDevicesRedirect() {
  return <Navigate replace to="/portal/profile?tab=devices" />
}
