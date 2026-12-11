import { PCCheckBinding, SecurityCenterBinding } from "../bindings/github.com/JavierGrecco/SOPTRAZ/desktop/internal/bindings";
import type { PCCheckJob, SecurityCenterJob, SecurityCenterRequest } from "./types";

interface PCCheckAPI {
  StartPCCheck(): Promise<PCCheckJob>;
  GetPCCheckJob(id: string): Promise<PCCheckJob>;
  CancelPCCheck(id: string): Promise<void>;
}
interface SecurityCenterAPI {
  StartSecurityCenter(request: SecurityCenterRequest): Promise<SecurityCenterJob>;
  GetSecurityCenterJob(id: string): Promise<SecurityCenterJob>;
  CancelSecurityCenter(id: string): Promise<void>;
}

const pcCheckBinding = PCCheckBinding as unknown as PCCheckAPI;
const securityCenterBinding = SecurityCenterBinding as unknown as SecurityCenterAPI;

export const pcCheckAPI: PCCheckAPI = {
  StartPCCheck: () => pcCheckBinding.StartPCCheck(),
  GetPCCheckJob: (id) => pcCheckBinding.GetPCCheckJob(id),
  CancelPCCheck: (id) => pcCheckBinding.CancelPCCheck(id),
};

export const securityCenterAPI: SecurityCenterAPI = {
  StartSecurityCenter: (request) => securityCenterBinding.StartSecurityCenter(request),
  GetSecurityCenterJob: (id) => securityCenterBinding.GetSecurityCenterJob(id),
  CancelSecurityCenter: (id) => securityCenterBinding.CancelSecurityCenter(id),
};
