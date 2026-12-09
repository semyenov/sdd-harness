# Spec: ui-notification-center

## ADDED Requirements

### Requirement: Header Notification Center for Unread L1/L2/L3 Items
The CTX Hub top navigation bar MUST display a notification bell with an unread count badge and a dropdown listing unread L1, L2, and L3 items with direct navigation and mark-as-read actions.

#### Scenario: Viewing and clearing unread notifications from the header
- **GIVEN** an authenticated user has 2 unread L1/L2 notifications
- **WHEN** the user opens any CTX Hub page and clicks the header notification bell
- **THEN** the badge displays `2` and the dropdown lists both items with their tier (`L1`/`L2`) and target link
- **AND** marking an item as read decrements the badge to `1` without a full page reload.

### Requirement: Optional Browser Desktop Push When Tab Is Backgrounded
The Notification Center MUST provide an opt-in Desktop Push toggle using the browser `Notification API` that dispatches OS notifications for new L1/L2 items only when permission is granted and the tab is in the background.

#### Scenario: Background tab receives L1 notification
- **GIVEN** the user has enabled Desktop Push and granted browser `Notification` permission
- **AND** the CTX Hub browser tab is in the background (`document.hidden === true`)
- **WHEN** a new L1 notification event arrives over SSE
- **THEN** the client displays a browser desktop notification with the item title and navigates to the item URL when clicked.
