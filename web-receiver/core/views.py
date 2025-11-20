from django.shortcuts import render
from django.contrib.auth import get_user_model

from files.models import File, ReceivedFile
def home_page_view(request):
    user = request.user
    if user.is_authenticated:
        files = File.objects.filter(owner=user).order_by("-uploaded_at")
        received_files = ReceivedFile.objects.filter(owner=user).order_by("-received_at")
        share_users = get_user_model().objects.filter(is_superuser=False).order_by("username")
    else:
        files = []
        received_files = []
        share_users = []
    context = {"files": files, "share_users": share_users, "received_files": received_files}
    return render(request, "dashboard.html", context)
