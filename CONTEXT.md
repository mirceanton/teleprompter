# Teleprompter

Devices share a room: some control what is shown, others display it.

## Language

**Room**:
One script and everyone connected to it. There is a single shared room in single-user mode, and one per session in multi-user mode. In code, a room is a `hub.Hub`.

**Session**:
A user's own room, plus who else may enter it. Multi-user mode only.
_Avoid_: using it for a room in single-user mode, or for a login

**Participant**:
One connected device. A device that reconnects is a new participant.
_Avoid_: client, user

**Controller**:
A participant that edits the script and issues commands.

**Teleprompter**:
A participant that displays the script and never issues commands.
_Avoid_: prompter, display

**Command**:
Something done to a room, such as starting playback or changing the script. Issued by a controller or an authorized HTTP request.
_Avoid_: event, broadcast

**Room state**:
What the room remembers so that a participant who joins later can catch up: the script, whether Markdown is on, whether it is playing, whether it is parked at the end, and each teleprompter's settings. Only commands change it, apart from settings being forgotten when their teleprompter leaves.

**Playing**:
A property of the room, not of a teleprompter. A room can be playing with no teleprompter connected, and keeps playing after a teleprompter reaches the end of the script.
