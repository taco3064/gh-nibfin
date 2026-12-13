import { getStartedCaption, getStartedFlow, organizationCaption, organizationFlow } from '@/app/lib/get-started-flow'
import { figureBlocks } from '@/app/llms/figure'
import { serialize } from '@/app/llms/md'

export const getStartedFlowText = () => serialize(figureBlocks(getStartedFlow, getStartedCaption))

export const organizationFlowText = () => serialize(figureBlocks(organizationFlow, organizationCaption))
