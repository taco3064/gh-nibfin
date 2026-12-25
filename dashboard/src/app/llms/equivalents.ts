// The text equivalent of every React component a docs page imports, by the
// component's export name. A component without an entry here fails the site
// build, so a new figure needs a text module beside it and one line below.

import type { Command } from '@/lib/operation'
import type { Changelog } from '@/app/lib/changelog'
import type { CaseStep } from '@/app/lib/self-repair-case'

import { ArchitectureDiagram } from '@/app/components/ArchitectureDiagram'
import { architectureDiagramText } from '@/app/components/ArchitectureDiagram.text'
import { ChangelogDelivered, ChangelogReleases } from '@/app/components/Changelog'
import { changelogDeliveredText, changelogReleasesText } from '@/app/components/Changelog.text'
import { ChatPlanFlow } from '@/app/components/ChatPlanFlow'
import { chatPlanFlowText } from '@/app/components/ChatPlanFlow.text'
import { ClaudeRoutes } from '@/app/components/ClaudeRoutes'
import { claudeRoutesText } from '@/app/components/ClaudeRoutes.text'
import { CommandIndex, CommandReference } from '@/app/components/CommandReference'
import { commandIndexText, commandReferenceText } from '@/app/components/CommandReference.text'
import { GetStartedFlow, OrganizationFlow } from '@/app/components/GetStartedFlow'
import { getStartedFlowText, organizationFlowText } from '@/app/components/GetStartedFlow.text'
import { GrowHelperFlow } from '@/app/components/GrowHelperFlow'
import { growHelperFlowText } from '@/app/components/GrowHelperFlow.text'
import { HomeAnimation } from '@/app/components/HomeAnimation'
import { homeAnimationText } from '@/app/components/HomeAnimation.text'
import { InChatCards } from '@/app/components/InChatCards'
import { inChatCardsText } from '@/app/components/InChatCards.text'
import { IntroVideo } from '@/app/components/IntroVideo'
import { introVideoText } from '@/app/components/IntroVideo.text'
import { IssueFlow } from '@/app/components/IssueFlow'
import { issueFlowText } from '@/app/components/IssueFlow.text'
import { LabelStates } from '@/app/components/LabelStates'
import { labelStatesText } from '@/app/components/LabelStates.text'
import { LivePage } from '@/app/components/live/LivePage'
import { livePageText } from '@/app/components/live/LivePage.text'
import { LiveSummary } from '@/app/components/LiveSummary'
import { liveSummaryText } from '@/app/components/LiveSummary.text'
import { PlanChatAnimation } from '@/app/components/PlanChatAnimation'
import { planChatAnimationText } from '@/app/components/PlanChatAnimation.text'
import { PracticeResults } from '@/app/components/PracticeResults'
import { practiceResultsText } from '@/app/components/PracticeResults.text'
import { RepositoryFiles } from '@/app/components/RepositoryFiles'
import { repositoryFilesText } from '@/app/components/RepositoryFiles.text'
import { SelfRepairCase } from '@/app/components/SelfRepairCase'
import { selfRepairCaseText } from '@/app/components/SelfRepairCase.text'
import { SelfRepairFlow } from '@/app/components/SelfRepairFlow'
import { selfRepairFlowText } from '@/app/components/SelfRepairFlow.text'
import { StageLanes } from '@/app/components/StageLanes'
import { stageLanesText } from '@/app/components/StageLanes.text'
import { StationDiagram } from '@/app/components/StationDiagram'
import { stationDiagramText } from '@/app/components/StationDiagram.text'
import { StoreBadges } from '@/app/components/StoreBadges'
import { storeBadgesText } from '@/app/components/StoreBadges.text'
import { VerificationAnimation } from '@/app/components/VerificationAnimation'
import { verificationAnimationText } from '@/app/components/VerificationAnimation.text'
import { VerificationLine } from '@/app/components/VerificationLine'
import { verificationLineText } from '@/app/components/VerificationLine.text'

export interface TextContext {
  // pageUrl is the absolute URL of the page the component is on.
  pageUrl: string
}

export interface Equivalent {
  component: unknown
  text: (props: { commands: readonly Command[]; changelog: Changelog; steps: CaseStep[]; summary: string }, context: TextContext) => string
}

export const equivalents: Record<string, Equivalent> = {
  ArchitectureDiagram: { component: ArchitectureDiagram, text: architectureDiagramText },
  ChangelogDelivered: { component: ChangelogDelivered, text: changelogDeliveredText },
  ChangelogReleases: { component: ChangelogReleases, text: changelogReleasesText },
  ChatPlanFlow: { component: ChatPlanFlow, text: chatPlanFlowText },
  GrowHelperFlow: { component: GrowHelperFlow, text: growHelperFlowText },
  ClaudeRoutes: { component: ClaudeRoutes, text: claudeRoutesText },
  CommandIndex: { component: CommandIndex, text: commandIndexText },
  CommandReference: { component: CommandReference, text: commandReferenceText },
  GetStartedFlow: { component: GetStartedFlow, text: getStartedFlowText },
  InChatCards: { component: InChatCards, text: inChatCardsText },
  HomeAnimation: { component: HomeAnimation, text: homeAnimationText },
  IntroVideo: { component: IntroVideo, text: introVideoText },
  IssueFlow: { component: IssueFlow, text: issueFlowText },
  LabelStates: { component: LabelStates, text: labelStatesText },
  LivePage: { component: LivePage, text: livePageText },
  LiveSummary: { component: LiveSummary, text: liveSummaryText },
  OrganizationFlow: { component: OrganizationFlow, text: organizationFlowText },
  PlanChatAnimation: { component: PlanChatAnimation, text: planChatAnimationText },
  PracticeResults: { component: PracticeResults, text: practiceResultsText },
  RepositoryFiles: { component: RepositoryFiles, text: repositoryFilesText },
  SelfRepairCase: { component: SelfRepairCase, text: selfRepairCaseText },
  SelfRepairFlow: { component: SelfRepairFlow, text: selfRepairFlowText },
  StageLanes: { component: StageLanes, text: stageLanesText },
  StationDiagram: { component: StationDiagram, text: stationDiagramText },
  StoreBadges: { component: StoreBadges, text: storeBadgesText },
  VerificationAnimation: { component: VerificationAnimation, text: verificationAnimationText },
  VerificationLine: { component: VerificationLine, text: verificationLineText },
}
